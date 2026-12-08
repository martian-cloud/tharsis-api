package auditevent

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/auth"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/plugin/secret"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/pagination"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/trn"
)

const (
	rootID      = "11111111-1111-1111-1111-111111111111"
	subID       = "22222222-2222-2222-2222-222222222222"
	workspaceID = "33333333-3333-3333-3333-333333333333"
	actorID     = "44444444-4444-4444-4444-444444444444"
	logID       = "55555555-5555-5555-5555-555555555555"
	otherLogID  = "66666666-6666-6666-6666-666666666666"
	adminID     = "0193a1b2-0000-7000-8000-0000000000ad"
)

func ptr[T any](v T) *T { return &v }

type mocks struct {
	caller     *auth.MockCaller
	namespaces *db.MockNamespaces
	logs       *db.MockAuditLogs
	events     *db.MockAuditEvents
	groups     *db.MockGroups
	workspaces *db.MockWorkspaces
	piiKeys    *db.MockAuditPIIKeys
	keyring    *audit.PIIKeyring
	// transactions, outbox and users serve the audit events reading and erasing personal data record.
	transactions *db.MockTransactions
	outbox       *db.MockAuditEventOutbox
	users        *db.MockUsers
	dbClient     *db.Client
}

func newTestService(t *testing.T) (Service, *mocks, context.Context) {
	m := &mocks{
		caller:     auth.NewMockCaller(t),
		namespaces: db.NewMockNamespaces(t),
		logs:       db.NewMockAuditLogs(t),
		events:     db.NewMockAuditEvents(t),
		groups:     db.NewMockGroups(t),
		workspaces: db.NewMockWorkspaces(t),
		piiKeys:    db.NewMockAuditPIIKeys(t),
		// Shared with the caller an erasure test builds, which reads the admin's admin mode through it.
		transactions: db.NewMockTransactions(t),
		outbox:       db.NewMockAuditEventOutbox(t),
		users:        db.NewMockUsers(t),
	}

	// An intermediate data key as the no-op secret manager plugin stores it: unencrypted.
	intermediateDataKeys := db.NewMockIntermediateDataKeys(t)
	intermediateDataKeys.On("GetActiveIntermediateDataKey", mock.Anything, db.IntermediateDataKeyUsageAuditPII).Return(&db.IntermediateDataKey{
		ID: "77777777-7777-7777-7777-777777777777", KeyUsage: db.IntermediateDataKeyUsageAuditPII,
		WrappedKey: []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32))),
	}, nil).Once()
	keyring := audit.NewPIIKeyring(&db.Client{AuditPIIKeys: m.piiKeys, IntermediateDataKeys: intermediateDataKeys}, &secret.NoopManager{}, "")
	require.NoError(t, keyring.Load(context.Background()))
	m.keyring = keyring

	testLogger, _ := logger.NewForTest()
	m.dbClient = &db.Client{
		Namespaces:       m.namespaces,
		AuditLogs:        m.logs,
		AuditEvents:      m.events,
		Groups:           m.groups,
		Workspaces:       m.workspaces,
		AuditPIIKeys:     m.piiKeys,
		Transactions:     m.transactions,
		AuditEventOutbox: m.outbox,
		Users:            m.users,
	}
	svc := NewService(testLogger, m.dbClient, m.keyring)

	return svc, m, auth.WithCaller(context.Background(), m.caller)
}

// adminContext returns a context whose caller is a system admin in admin mode, as a real user caller, so an audit
// event the service records resolves its actor as it does in production.
func adminContext(m *mocks) context.Context {
	admin := &models.User{Metadata: models.ResourceMetadata{ID: adminID}, Admin: true, AdminModeExpiration: ptr(time.Now().Add(time.Hour))}
	m.users.On("GetUserByID", mock.Anything, adminID).Return(admin, nil).Maybe()
	return auth.WithCaller(context.Background(), auth.NewUserCaller(admin, nil, m.dbClient, nil, nil))
}

func TestGetAuditEvents_Namespace(t *testing.T) {
	openLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID)}
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	rootLineage := []db.NamespaceRef{{Path: "root", GroupID: ptr(rootID)}}
	subLineage := append(rootLineage, db.NamespaceRef{Path: "root/sub", GroupID: ptr(subID)})
	workspaceLineage := append(subLineage, db.NamespaceRef{Path: "root/sub/ws", WorkspaceID: ptr(workspaceID)})

	tests := []struct {
		authErr        error
		log            *models.AuditLog
		input          *GetAuditEventsInput
		wantLineageID  *string
		wantAfter      *string
		name           string
		path           string
		wantPermission models.Permission
		wantErrCode    errors.CodeType
		lineage        []db.NamespaceRef
		wantFirst      int32
		wantEmpty      bool
	}{
		{
			name:           "a root group reads its whole log",
			path:           "root",
			lineage:        rootLineage,
			log:            openLog,
			input:          &GetAuditEventsInput{},
			wantPermission: models.ViewGroupPermission,
			wantFirst:      DefaultPageSize,
		},
		{
			name:           "a subgroup searches its subtree in its root's log",
			path:           "root/sub",
			lineage:        subLineage,
			log:            openLog,
			input:          &GetAuditEventsInput{PageOptions: &PageOptions{First: ptr(int32(500)), After: ptr("cursor-1")}},
			wantPermission: models.ViewGroupPermission,
			wantLineageID:  ptr(subID),
			wantAfter:      ptr("cursor-1"),
			wantFirst:      MaxPageSize,
		},
		{
			name:           "a workspace reads its events from its root's log",
			path:           "root/sub/ws",
			lineage:        workspaceLineage,
			log:            openLog,
			input:          &GetAuditEventsInput{},
			wantPermission: models.ViewWorkspacePermission,
			wantLineageID:  ptr(workspaceID),
			wantFirst:      DefaultPageSize,
		},
		{
			name:    "filters are passed through",
			path:    "root",
			lineage: rootLineage,
			log:     openLog,
			input: &GetAuditEventsInput{Filter: &EventFilter{
				TimeRangeStart: &start,
				ActorID:        ptr(actorID),
				Actions:        []audit.Action{audit.ActionNamespaceMembershipUpdate},
			}},
			wantPermission: models.ViewGroupPermission,
			wantFirst:      DefaultPageSize,
		},
		{
			name:        "a namespace that doesn't exist is not found",
			path:        "root/missing",
			lineage:     rootLineage,
			input:       &GetAuditEventsInput{},
			wantErrCode: errors.ENotFound,
		},
		{
			name:           "the caller must be able to view the namespace",
			path:           "root",
			lineage:        rootLineage,
			authErr:        errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			input:          &GetAuditEventsInput{},
			wantPermission: models.ViewGroupPermission,
			wantErrCode:    errors.EForbidden,
		},
		{
			name:        "a negative page size is rejected",
			path:        "root",
			input:       &GetAuditEventsInput{PageOptions: &PageOptions{First: ptr(int32(-1))}},
			wantErrCode: errors.EInvalid,
		},
		{
			name:        "an unknown action is rejected",
			path:        "root",
			input:       &GetAuditEventsInput{Filter: &EventFilter{Actions: []audit.Action{"nope.nope"}}},
			wantErrCode: errors.EInvalid,
		},
		{
			name:           "a root without an open log has no events",
			path:           "root",
			lineage:        rootLineage,
			log:            &models.AuditLog{Metadata: models.ResourceMetadata{ID: otherLogID}, RootGroupID: ptr(rootID), ClosedAt: ptr(time.Now())},
			input:          &GetAuditEventsInput{},
			wantPermission: models.ViewGroupPermission,
			wantEmpty:      true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, m, ctx := newTestService(t)
			test.input.NamespacePath = &test.path

			if test.lineage != nil {
				m.namespaces.On("GetNamespaceLineage", mock.Anything, test.path).Return(test.lineage, nil)
			}

			if test.wantPermission != (models.Permission{}) {
				m.caller.On("RequirePermission", mock.Anything, test.wantPermission, mock.Anything).Return(test.authErr)
			}

			if test.log != nil {
				m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(test.log, nil)
			}

			if test.wantErrCode == "" && !test.wantEmpty {
				m.events.On("GetAuditEvents", mock.Anything, mock.MatchedBy(func(in *db.GetAuditEventsInput) bool {
					ok := in.LogID != nil && *in.LogID == logID && *in.PaginationOptions.First == test.wantFirst &&
						assert.ObjectsAreEqual(test.wantAfter, in.PaginationOptions.After) &&
						assert.ObjectsAreEqual(test.wantLineageID, in.Filter.LineageID)
					if test.input.Filter != nil {
						ok = ok && in.Filter.TimeRangeStart.Equal(*test.input.Filter.TimeRangeStart) &&
							assert.ObjectsAreEqual(test.input.Filter.ActorID, in.Filter.ActorID) &&
							assert.ObjectsAreEqual([]string{string(audit.ActionNamespaceMembershipUpdate)}, in.Filter.Actions)
					}
					return ok
				})).Return(&db.AuditEventsResult{PageInfo: &pagination.PageInfo{HasNextPage: true}, Events: []models.AuditEvent{{LogID: logID}}}, nil)
			}

			result, err := svc.GetAuditEvents(ctx, test.input)
			if test.wantErrCode != "" {
				assert.Equal(t, test.wantErrCode, errors.ErrorCode(err))
				return
			}
			require.NoError(t, err)

			if test.wantEmpty {
				assert.Empty(t, result.Events)
				return
			}
			assert.Len(t, result.Events, 1)
			assert.True(t, result.PageInfo.HasNextPage)
		})
	}
}

func TestGetAuditEvents_AllLogs(t *testing.T) {
	t.Run("only system admins can read every log", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("reads every log, continuing from the cursor", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)

		m.events.On("GetAuditEvents", mock.Anything, mock.MatchedBy(func(in *db.GetAuditEventsInput) bool {
			return in.LogID == nil && *in.PaginationOptions.First == 10 && assert.ObjectsAreEqual(ptr("cursor-1"), in.PaginationOptions.After)
		})).Return(&db.AuditEventsResult{PageInfo: &pagination.PageInfo{}, Events: []models.AuditEvent{{LogID: otherLogID}}}, nil)

		result, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{PageOptions: &PageOptions{First: ptr(int32(10)), After: ptr("cursor-1")}})
		require.NoError(t, err)
		assert.Len(t, result.Events, 1)
	})

	t.Run("filters are validated", func(t *testing.T) {
		svc, _, ctx := newTestService(t)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{Filter: &EventFilter{ActorID: ptr("not-a-uuid")}})
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})
}

func TestGetAuditEvents_SystemLogOnly(t *testing.T) {
	t.Run("only system admins can read the system log", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{SystemLogOnly: true})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("can't be combined with a namespace", func(t *testing.T) {
		svc, _, ctx := newTestService(t)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{SystemLogOnly: true, NamespacePath: ptr("root")})
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
	})

	t.Run("reads only the system log", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.logs.On("GetAuditLogForRoot", mock.Anything, (*string)(nil)).Return(&models.AuditLog{Metadata: models.ResourceMetadata{ID: otherLogID}}, nil)

		m.events.On("GetAuditEvents", mock.Anything, mock.MatchedBy(func(in *db.GetAuditEventsInput) bool {
			return in.LogID != nil && *in.LogID == otherLogID
		})).Return(&db.AuditEventsResult{PageInfo: &pagination.PageInfo{}, Events: []models.AuditEvent{{LogID: otherLogID}}}, nil)

		result, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{SystemLogOnly: true})
		require.NoError(t, err)
		assert.Len(t, result.Events, 1)
	})

	t.Run("no events without a system log", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.logs.On("GetAuditLogForRoot", mock.Anything, (*string)(nil)).Return(nil, nil)

		result, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{SystemLogOnly: true})
		require.NoError(t, err)
		assert.Empty(t, result.Events)
	})
}

func TestGetAuditEvents_ActorIP(t *testing.T) {
	t.Run("only system admins in admin mode can search by IP", func(t *testing.T) {
		for name, namespacePath := range map[string]*string{"every log": nil, "a namespace": ptr("root")} {
			t.Run(name, func(t *testing.T) {
				svc, m, ctx := newTestService(t)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)

				_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{
					NamespacePath: namespacePath,
					Filter:        &EventFilter{ActorIP: ptr("203.0.113.7")},
				})
				assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
			})
		}
	})

	t.Run("a system admin's search reads the range", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)

		m.events.On("GetAuditEvents", mock.Anything, mock.MatchedBy(func(in *db.GetAuditEventsInput) bool {
			return in.Filter.ActorIPRange != nil && *in.Filter.ActorIPRange == "203.0.113.0/24"
		})).Return(&db.AuditEventsResult{PageInfo: &pagination.PageInfo{}, Events: []models.AuditEvent{}}, nil)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{Filter: &EventFilter{ActorIP: ptr("203.0.113.9/24")}})
		require.NoError(t, err)
	})
}

func TestParseIPRange(t *testing.T) {
	for value, want := range map[string]string{
		"203.0.113.7":            "203.0.113.7/32",
		"203.0.113.9/24":         "203.0.113.0/24",
		"2001:DB8::1":            "2001:db8::1/128",
		"2001:db8::1/32":         "2001:db8::/32",
		"::ffff:203.0.113.7":     "203.0.113.7/32",
		"::ffff:203.0.113.0/120": "203.0.113.0/24",
		"fe80::1%eth0":           "fe80::1/128",
	} {
		t.Run(value, func(t *testing.T) {
			got, err := parseIPRange(value)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	for _, value := range []string{"", "not-an-ip", "203.0.113.0/33", "203.0.113.7:443", "::ffff:0:0/95"} {
		t.Run("invalid "+value, func(t *testing.T) {
			_, err := parseIPRange(value)
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))
		})
	}
}

func TestBuildFilter(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour

	t.Run("the time range defaults to the maximum before now", func(t *testing.T) {
		filter, err := buildFilter(nil, MaxNamespaceTimeRange, now)
		require.NoError(t, err)
		assert.Equal(t, now, *filter.TimeRangeEnd)
		assert.Equal(t, now.Add(-MaxNamespaceTimeRange), *filter.TimeRangeStart)

		end := now.Add(-100 * day)
		filter, err = buildFilter(&EventFilter{TimeRangeEnd: &end}, MaxAllLogsTimeRange, now)
		require.NoError(t, err)
		assert.Equal(t, end.Add(-MaxAllLogsTimeRange), *filter.TimeRangeStart, "an earlier range keeps its length")
	})

	t.Run("the time range is capped", func(t *testing.T) {
		tooLong := now.Add(-MaxNamespaceTimeRange - timeRangeSlack - time.Second)
		_, err := buildFilter(&EventFilter{TimeRangeStart: &tooLong}, MaxNamespaceTimeRange, now)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err))

		// The UI asks for the cap before its own now, rounded down to the minute, and leaves the end open.
		clientStart := now.Add(-MaxNamespaceTimeRange - 59*time.Second)
		_, err = buildFilter(&EventFilter{TimeRangeStart: &clientStart}, MaxNamespaceTimeRange, now)
		assert.NoError(t, err, "a range that runs past the cap by a client's rounding and clock drift is accepted")

		start, end := now.Add(-200*day), now.Add(-110*day)
		_, err = buildFilter(&EventFilter{TimeRangeStart: &start, TimeRangeEnd: &end}, MaxNamespaceTimeRange, now)
		assert.NoError(t, err, "any 90-day range can be searched, not only the latest")

		_, err = buildFilter(&EventFilter{TimeRangeStart: &end, TimeRangeEnd: &start}, MaxNamespaceTimeRange, now)
		assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), "the start must be before the end")
	})

	t.Run("resource types are the actions on them, ANDed with any actions", func(t *testing.T) {
		filter, err := buildFilter(&EventFilter{ResourceTypes: []trn.Type{trn.TypeUser}}, MaxNamespaceTimeRange, now)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{
			string(audit.ActionUserAdminModeActivate), string(audit.ActionUserAdminModeDeactivate), string(audit.ActionUserAuditPIIErase), string(audit.ActionUserAuditPIIDecrypt),
			string(audit.ActionUserLogin), string(audit.ActionUserLogout), string(audit.ActionUserCreate), string(audit.ActionUserUpdate),
			string(audit.ActionUserDelete), string(audit.ActionUserAdminStatusUpdate), string(audit.ActionUserPasswordSet),
		}, filter.Actions)
		assert.False(t, filter.matchesNothing)

		filter, err = buildFilter(&EventFilter{
			ResourceTypes: []trn.Type{trn.TypeUser},
			Actions:       []audit.Action{audit.ActionUserAdminModeActivate, audit.ActionNamespaceMembershipUpdate},
		}, MaxNamespaceTimeRange, now)
		require.NoError(t, err)
		assert.Equal(t, []string{string(audit.ActionUserAdminModeActivate)}, filter.Actions)

		filter, err = buildFilter(&EventFilter{
			ResourceTypes: []trn.Type{trn.TypeUser},
			Actions:       []audit.Action{audit.ActionNamespaceMembershipUpdate},
		}, MaxNamespaceTimeRange, now)
		require.NoError(t, err)
		assert.True(t, filter.matchesNothing)
	})

	t.Run("the other filters are validated and passed through", func(t *testing.T) {
		target := "77777777-7777-7777-7777-777777777777"
		filter, err := buildFilter(&EventFilter{
			ActorTypes:     []audit.ActorType{audit.ActorTypeUser},
			OutcomeResults: []audit.OutcomeResult{audit.OutcomeResultDenied},
			AdminModeOnly:  true,
			RequestID:      ptr("req-1"),
			TargetID:       &target,
		}, MaxNamespaceTimeRange, now)
		require.NoError(t, err)
		assert.Equal(t, []string{"user"}, filter.ActorTypes)
		assert.Equal(t, []string{"denied"}, filter.OutcomeResults)
		assert.True(t, filter.AdminModeOnly)
		assert.Equal(t, "req-1", *filter.RequestID)
		assert.Equal(t, target, *filter.TargetID)

		for name, input := range map[string]*EventFilter{
			"actor type":     {ActorTypes: []audit.ActorType{"robot"}},
			"outcome result": {OutcomeResults: []audit.OutcomeResult{"maybe"}},
			"target ID":      {TargetID: ptr("not-a-uuid")},
			"request ID":     {RequestID: ptr("")},
		} {
			_, err := buildFilter(input, MaxNamespaceTimeRange, now)
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), name)
		}
	})

	t.Run("exclusions", func(t *testing.T) {
		actor, other := "11111111-1111-1111-1111-111111111111", "22222222-2222-2222-2222-222222222222"

		type testCase struct {
			name   string
			input  *EventFilter
			expect func(t *testing.T, filter *searchFilter)
		}

		testCases := []testCase{
			{
				name:  "excluded actions are left for the query",
				input: &EventFilter{Exclude: EventExclusions{Actions: []audit.Action{audit.ActionRunCreate}}},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Empty(t, filter.Actions)
					assert.Equal(t, []string{string(audit.ActionRunCreate)}, filter.ExcludedActions)
				},
			},
			{
				name: "excluded actions and resource types are removed from the included actions",
				input: &EventFilter{
					Actions: []audit.Action{audit.ActionRunCreate, audit.ActionUserLogin, audit.ActionNamespaceMembershipUpdate},
					Exclude: EventExclusions{Actions: []audit.Action{audit.ActionRunCreate}, ResourceTypes: []trn.Type{trn.TypeUser}},
				},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Equal(t, []string{string(audit.ActionNamespaceMembershipUpdate)}, filter.Actions)
					assert.Empty(t, filter.ExcludedActions)
					assert.False(t, filter.matchesNothing)
				},
			},
			{
				name: "excluding every included action matches nothing",
				input: &EventFilter{
					Actions: []audit.Action{audit.ActionRunCreate},
					Exclude: EventExclusions{Actions: []audit.Action{audit.ActionRunCreate}},
				},
				expect: func(t *testing.T, filter *searchFilter) { assert.True(t, filter.matchesNothing) },
			},
			{
				name:  "excluding success reads only failures",
				input: &EventFilter{Exclude: EventExclusions{OutcomeResults: []audit.OutcomeResult{audit.OutcomeResultSuccess}}},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Equal(t, []string{"failure", "denied"}, filter.OutcomeResults)
				},
			},
			{
				name: "excluded actor types are removed from the included ones",
				input: &EventFilter{
					ActorTypes: []audit.ActorType{audit.ActorTypeUser, audit.ActorTypeJob},
					Exclude:    EventExclusions{ActorTypes: []audit.ActorType{audit.ActorTypeJob}},
				},
				expect: func(t *testing.T, filter *searchFilter) { assert.Equal(t, []string{"user"}, filter.ActorTypes) },
			},
			{
				name:  "excluding every result matches nothing",
				input: &EventFilter{Exclude: EventExclusions{OutcomeResults: audit.OutcomeResults()}},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Empty(t, filter.OutcomeResults)
					assert.True(t, filter.matchesNothing)
				},
			},
			{
				name:  "an excluded actor is left for the query",
				input: &EventFilter{Exclude: EventExclusions{ActorID: &actor}},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Equal(t, actor, *filter.ExcludedActorID)
				},
			},
			{
				name:  "excluding another actor than the one searched for changes nothing",
				input: &EventFilter{ActorID: &actor, Exclude: EventExclusions{ActorID: &other}},
				expect: func(t *testing.T, filter *searchFilter) {
					assert.Nil(t, filter.ExcludedActorID)
					assert.False(t, filter.matchesNothing)
				},
			},
			{
				name:   "excluding the actor searched for matches nothing",
				input:  &EventFilter{ActorID: &actor, Exclude: EventExclusions{ActorID: &actor}},
				expect: func(t *testing.T, filter *searchFilter) { assert.True(t, filter.matchesNothing) },
			},
		}

		for _, test := range testCases {
			t.Run(test.name, func(t *testing.T) {
				filter, err := buildFilter(test.input, MaxNamespaceTimeRange, now)
				require.NoError(t, err)
				test.expect(t, filter)
			})
		}

		for name, exclude := range map[string]EventExclusions{
			"actor ID":       {ActorID: ptr("not-a-uuid")},
			"action":         {Actions: []audit.Action{"run.explode"}},
			"actor type":     {ActorTypes: []audit.ActorType{"robot"}},
			"outcome result": {OutcomeResults: []audit.OutcomeResult{"maybe"}},
		} {
			_, err := buildFilter(&EventFilter{Exclude: exclude}, MaxNamespaceTimeRange, now)
			assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), name)
		}
	})
}

func TestGetAuditEvents_NamespaceOnly(t *testing.T) {
	openLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID)}
	subLineage := []db.NamespaceRef{{Path: "root", GroupID: ptr(rootID)}, {Path: "root/sub", GroupID: ptr(subID)}}

	t.Run("without descendants, a namespace's own events are searched", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.namespaces.On("GetNamespaceLineage", mock.Anything, "root/sub").Return(subLineage, nil)
		m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(nil)
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog, nil)
		m.events.On("GetAuditEvents", mock.Anything, mock.MatchedBy(func(in *db.GetAuditEventsInput) bool {
			return *in.Filter.LineageID == subID && *in.Filter.NamespaceID == subID
		})).Return(&db.AuditEventsResult{PageInfo: &pagination.PageInfo{}, Events: []models.AuditEvent{}}, nil)

		_, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{NamespacePath: ptr("root/sub"), Filter: &EventFilter{IncludeDescendants: ptr(false)}})
		require.NoError(t, err)
	})

	t.Run("filters that can't match run no search, after the caller is authorized", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.namespaces.On("GetNamespaceLineage", mock.Anything, "root/sub").Return(subLineage, nil)
		m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(nil)
		m.logs.On("GetAuditLogForRoot", mock.Anything, ptr(rootID)).Return(openLog, nil)

		result, err := svc.GetAuditEvents(ctx, &GetAuditEventsInput{NamespacePath: ptr("root/sub"), Filter: &EventFilter{
			ResourceTypes: []trn.Type{trn.TypeUser},
			Actions:       []audit.Action{audit.ActionNamespaceMembershipUpdate},
		}})
		require.NoError(t, err)
		assert.Empty(t, result.Events)
	})
}

func TestGetAuditEventByID(t *testing.T) {
	const eventID = "019a6b5e-0000-7000-8000-000000000000"

	openLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID)}
	closedLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID), ClosedAt: ptr(time.Now())}
	systemLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}}

	// The event happened in root/sub/ws.
	workspaceEvent := &models.AuditEvent{
		Metadata:   models.ResourceMetadata{ID: eventID},
		LogID:      logID,
		GroupID:    ptr(subID),
		LineageIDs: []string{rootID, subID, workspaceID},
	}

	root := &models.Group{Metadata: models.ResourceMetadata{ID: rootID}, FullPath: "root"}
	sub := &models.Group{Metadata: models.ResourceMetadata{ID: subID}, ParentID: rootID, FullPath: "root/sub"}
	workspace := &models.Workspace{Metadata: models.ResourceMetadata{ID: workspaceID}, FullPath: "root/sub/ws"}
	movedSub := &models.Group{Metadata: models.ResourceMetadata{ID: subID}, ParentID: "77777777-7777-7777-7777-777777777777", FullPath: "other/sub"}
	movedWorkspace := &models.Workspace{Metadata: models.ResourceMetadata{ID: workspaceID}, FullPath: "other/sub/ws"}

	forbidden := errors.New("forbidden", errors.WithErrorCode(errors.EForbidden))
	// A caller without even view access on a namespace gets not found from the permission check.
	notFound := errors.New("not found", errors.WithErrorCode(errors.ENotFound))

	type permissionCheck struct {
		err        error
		permission models.Permission
	}

	tests := []struct {
		event     *models.AuditEvent
		log       *models.AuditLog
		root      *models.Group
		sub       *models.Group
		workspace *models.Workspace
		name      string
		// checks are the permission checks expected, in order, and their results.
		checks      []permissionCheck
		wantErrCode errors.CodeType
		adminMode   bool
		// loadsDescendants is set when the check on the root doesn't settle it, so the sub group and the workspace
		// are loaded.
		loadsDescendants bool
	}{
		{
			name:        "an event that doesn't exist is not found",
			wantErrCode: errors.ENotFound,
		},
		{
			name:      "a system admin in admin mode reads any event without a permission check",
			event:     workspaceEvent,
			adminMode: true,
		},
		{
			name:        "an event in a closed log is for system admins only",
			event:       workspaceEvent,
			log:         closedLog,
			wantErrCode: errors.EForbidden,
		},
		{
			name:        "a system-log event is for system admins only",
			event:       &models.AuditEvent{Metadata: models.ResourceMetadata{ID: eventID}, LogID: logID},
			log:         systemLog,
			wantErrCode: errors.EForbidden,
		},
		{
			name:        "an event in a log whose root group is gone is forbidden",
			event:       workspaceEvent,
			log:         openLog,
			wantErrCode: errors.EForbidden,
		},
		{
			name:   "a root group viewer reads the event with one check",
			event:  workspaceEvent,
			log:    openLog,
			root:   root,
			checks: []permissionCheck{{permission: models.ViewGroupPermission}},
		},
		{
			name:             "a viewer of only the workspace reads the event",
			event:            workspaceEvent,
			log:              openLog,
			root:             root,
			sub:              sub,
			workspace:        workspace,
			loadsDescendants: true,
			checks: []permissionCheck{
				{permission: models.ViewGroupPermission, err: forbidden},
				{permission: models.ViewGroupPermission, err: forbidden},
				{permission: models.ViewWorkspacePermission},
			},
		},
		{
			name:             "a viewer of only the workspace reads the event when its ancestors report not found",
			event:            workspaceEvent,
			log:              openLog,
			root:             root,
			sub:              sub,
			workspace:        workspace,
			loadsDescendants: true,
			checks: []permissionCheck{
				{permission: models.ViewGroupPermission, err: notFound},
				{permission: models.ViewGroupPermission, err: notFound},
				{permission: models.ViewWorkspacePermission},
			},
		},
		{
			name:             "a caller who can view none of the namespaces is denied",
			event:            workspaceEvent,
			log:              openLog,
			root:             root,
			sub:              sub,
			workspace:        workspace,
			loadsDescendants: true,
			checks: []permissionCheck{
				{permission: models.ViewGroupPermission, err: notFound},
				{permission: models.ViewGroupPermission, err: notFound},
				{permission: models.ViewWorkspacePermission, err: notFound},
			},
			wantErrCode: errors.ENotFound,
		},
		{
			name:  "namespaces moved to another root aren't checked, as their views read that root's log",
			event: workspaceEvent,
			log:   openLog,
			root:  root,
			sub:   movedSub,
			// Only the root is checked.
			workspace:        movedWorkspace,
			loadsDescendants: true,
			checks:           []permissionCheck{{permission: models.ViewGroupPermission, err: forbidden}},
			wantErrCode:      errors.EForbidden,
		},
		{
			name:             "deleted namespaces are skipped",
			event:            workspaceEvent,
			log:              openLog,
			root:             root,
			loadsDescendants: true,
			checks:           []permissionCheck{{permission: models.ViewGroupPermission, err: forbidden}},
			wantErrCode:      errors.EForbidden,
		},
		{
			name:        "an error other than forbidden is returned at once",
			event:       workspaceEvent,
			log:         openLog,
			root:        root,
			checks:      []permissionCheck{{permission: models.ViewGroupPermission, err: errors.New("boom", errors.WithErrorCode(errors.EInternal))}},
			wantErrCode: errors.EInternal,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, m, ctx := newTestService(t)

			m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(test.event, nil)

			if test.event != nil {
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(test.adminMode)
			}

			if test.event != nil && !test.adminMode {
				m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(test.log, nil)
			}

			if test.log != nil && test.log.RootGroupID != nil && test.log.ClosedAt == nil {
				m.groups.On("GetGroupByID", mock.Anything, rootID).Return(test.root, nil)
			}

			for _, check := range test.checks {
				m.caller.On("RequirePermission", mock.Anything, check.permission, mock.Anything).Return(check.err).Once()
			}

			if test.loadsDescendants {
				m.groups.On("GetGroupByID", mock.Anything, subID).Return(test.sub, nil)
				m.workspaces.On("GetWorkspaceByID", mock.Anything, workspaceID).Return(test.workspace, nil)
			}

			event, err := svc.GetAuditEventByID(ctx, eventID)

			m.caller.AssertNumberOfCalls(t, "RequirePermission", len(test.checks))

			if test.wantErrCode != "" {
				assert.Equal(t, test.wantErrCode, errors.ErrorCode(err), err)
				assert.Nil(t, event)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.event, event)
		})
	}
}

func TestGetAuditLogByID(t *testing.T) {
	openLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID)}
	closedLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}, RootGroupID: ptr(rootID), ClosedAt: ptr(time.Now())}
	systemLog := &models.AuditLog{Metadata: models.ResourceMetadata{ID: logID}}

	tests := []struct {
		log         *models.AuditLog
		authErr     error
		name        string
		wantErrCode errors.CodeType
		adminMode   bool
		wantCheck   bool
	}{
		{name: "a log that doesn't exist is not found", wantErrCode: errors.ENotFound},
		{name: "a system admin in admin mode reads a closed log", log: closedLog, adminMode: true},
		{name: "a system admin in admin mode reads the system log", log: systemLog, adminMode: true},
		{name: "a closed log is for system admins only", log: closedLog, wantErrCode: errors.EForbidden},
		{name: "the system log is for system admins only", log: systemLog, wantErrCode: errors.EForbidden},
		{name: "a root group viewer reads its open log", log: openLog, wantCheck: true},
		{
			name:        "a caller who can't view the root can't read its log",
			log:         openLog,
			authErr:     errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			wantCheck:   true,
			wantErrCode: errors.EForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, m, ctx := newTestService(t)

			m.logs.On("GetAuditLogByID", mock.Anything, logID).Return(test.log, nil)
			if test.log != nil {
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(test.adminMode)
			}
			if test.wantCheck {
				m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.authErr)
			}

			log, err := svc.GetAuditLogByID(ctx, logID)

			if test.wantErrCode != "" {
				assert.Equal(t, test.wantErrCode, errors.ErrorCode(err), err)
				assert.Nil(t, log)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, test.log, log)
		})
	}
}

func TestGetAuditLogsByIDs(t *testing.T) {
	viewable := models.AuditLog{Metadata: models.ResourceMetadata{ID: "11111111-1111-1111-1111-111111111111"}, RootGroupID: ptr(rootID)}
	hidden := models.AuditLog{Metadata: models.ResourceMetadata{ID: "33333333-3333-3333-3333-333333333333"}, RootGroupID: ptr(rootID)}
	system := models.AuditLog{Metadata: models.ResourceMetadata{ID: "44444444-4444-4444-4444-444444444444"}}
	ids := []string{viewable.Metadata.ID, hidden.Metadata.ID, system.Metadata.ID}

	tests := []struct {
		// hiddenErr is the permission check's result for the second log; the first always passes.
		hiddenErr error
		name      string
		wantLogs  []models.AuditLog
		wantErr   bool
		adminMode bool
	}{
		{name: "a system admin in admin mode reads every log", adminMode: true, wantLogs: []models.AuditLog{viewable, hidden, system}},
		{
			name:      "logs the caller can't read are left out",
			hiddenErr: errors.New("forbidden", errors.WithErrorCode(errors.EForbidden)),
			wantLogs:  []models.AuditLog{viewable},
		},
		{name: "a permission check that fails for another reason fails the call", hiddenErr: errors.New("db down"), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			svc, m, ctx := newTestService(t)

			m.logs.On("GetAuditLogsByIDs", mock.Anything, ids).Return([]models.AuditLog{viewable, hidden, system}, nil)
			m.caller.On("IsAdminModeActivated", mock.Anything).Return(test.adminMode)
			if !test.adminMode {
				m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(nil).Once()
				m.caller.On("RequirePermission", mock.Anything, models.ViewGroupPermission, mock.Anything).Return(test.hiddenErr).Once()
			}

			logs, err := svc.GetAuditLogsByIDs(ctx, ids)

			if test.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.wantLogs, logs)
		})
	}
}

func TestDecryptActorPII(t *testing.T) {
	const (
		eventID = "019a6b5e-0000-7000-8000-000000000001"
		kid     = "88888888-8888-8888-8888-888888888888"
	)

	payload := []byte(`{"actor":{"auth":{"method":"user_session"},"id":"` + actorID + `","type":"user"},"outcome":{"result":"success"}}`)

	// sealedEvent creates a real key for the actor through the keyring, as the log worker does, and returns an
	// event sealed with the actor's envelope and the key's stored row.
	sealedEvent := func(t *testing.T, m *mocks) (*models.AuditEvent, db.AuditPIIKey) {
		var stored db.AuditPIIKey
		m.piiKeys.On("GetLiveKeys", mock.Anything, []string{actorID}).Return([]db.AuditPIIKey{}, nil).Once()
		m.piiKeys.On("CreateKey", mock.Anything, mock.Anything).
			Return(func(_ context.Context, key *db.AuditPIIKey) (*db.AuditPIIKey, error) {
				stored = *key
				stored.ID = kid
				return &stored, nil
			}).Once()
		live, err := m.keyring.LiveKeys(context.Background(), []string{actorID})
		require.NoError(t, err)

		envelope := live[actorID].Seal(eventID, []byte(`{"email":"jane@example.com","user_agent":"curl/8","username":"jane"}`))
		eventBytes, _, err := audit.SealEvent(payload, eventID, envelope)
		require.NoError(t, err)

		return &models.AuditEvent{Metadata: models.ResourceMetadata{ID: eventID}, EventBytes: eventBytes}, stored
	}

	t.Run("refuses a caller without admin mode before reading the event", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)

		pii, err := svc.DecryptActorPII(ctx, eventID)
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
		assert.Nil(t, pii)
	})

	t.Run("an event that doesn't exist is not found", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(nil, nil).Once()

		pii, err := svc.DecryptActorPII(ctx, eventID)
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err))
		assert.Nil(t, pii)
	})

	// expectRead expects the read to be recorded in the system log, naming the user and the event but none of the
	// data, and returns the outbox call so a test can fail it.
	expectRead := func(m *mocks) *mock.Call {
		return m.outbox.On("CreateOutboxEvent", mock.Anything, mock.MatchedBy(func(record *db.AuditOutboxEvent) bool {
			event, err := audit.ParseEvent(record.Payload)
			if err != nil || record.RootGroupID != nil {
				return false
			}
			details, err := audit.ParseDetails(event.DetailsSchema, event.Details)
			return err == nil && event.Action == audit.ActionUserAuditPIIDecrypt && event.Actor.ID == adminID &&
				assert.ObjectsAreEqual([]audit.Target{{Type: trn.TypeUser, ID: actorID}}, event.Targets) &&
				assert.ObjectsAreEqual(&audit.UserAuditPIIDecryptDetails{EventID: eventID}, details) &&
				!strings.Contains(string(record.Payload), "jane")
		})).Return(&db.AuditOutboxEvent{}, nil).Once()
	}

	t.Run("decrypts the actor's personal data for a system admin in admin mode, and records the read", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		event, stored := sealedEvent(t, m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil).Once()
		m.piiKeys.On("GetKeyByID", mock.Anything, kid).Return(&stored, nil).Once()
		expectRead(m)

		pii, err := svc.DecryptActorPII(ctx, eventID)
		require.NoError(t, err)
		require.NotNil(t, pii)
		assert.Equal(t, "jane", pii.Username)
		assert.Equal(t, "jane@example.com", pii.Email)
		assert.Equal(t, "curl/8", pii.UserAgent)
	})

	t.Run("doesn't decrypt when the read can't be recorded", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		event, _ := sealedEvent(t, m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil).Once()
		m.outbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).Return(nil, errors.New("outbox unavailable")).Once()

		pii, err := svc.DecryptActorPII(ctx, eventID)
		assert.Error(t, err)
		assert.Nil(t, pii)
	})

	t.Run("records a read that fails to decrypt", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		event, _ := sealedEvent(t, m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil).Once()
		expectRead(m)
		m.piiKeys.On("GetKeyByID", mock.Anything, kid).Return(nil, errors.New("database unavailable")).Once()

		pii, err := svc.DecryptActorPII(ctx, eventID)
		assert.Error(t, err)
		assert.Nil(t, pii)
	})

	t.Run("is nil once the user's key is destroyed, and still records the read", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		event, stored := sealedEvent(t, m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).Return(event, nil).Once()
		destroyed := db.AuditPIIKey{ID: kid, UserID: actorID, IntermediateDataKeyID: stored.IntermediateDataKeyID, DestroyedAt: ptr(time.Now())}
		m.piiKeys.On("GetKeyByID", mock.Anything, kid).Return(&destroyed, nil).Once()
		expectRead(m)

		pii, err := svc.DecryptActorPII(ctx, eventID)
		require.NoError(t, err)
		assert.Nil(t, pii)
	})

	t.Run("is nil without reading keys for an event with no envelope, and still records the read", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).
			Return(&models.AuditEvent{Metadata: models.ResourceMetadata{ID: eventID}, EventBytes: payload}, nil).Once()
		expectRead(m)

		pii, err := svc.DecryptActorPII(ctx, eventID)
		require.NoError(t, err)
		assert.Nil(t, pii)
	})

	t.Run("records nothing for a machine actor, which has no personal data", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		machine := []byte(`{"actor":{"auth":{"method":"service_account_token"},"id":"` + actorID + `","type":"service_account"},"outcome":{"result":"success"}}`)
		m.events.On("GetAuditEventByID", mock.Anything, eventID).
			Return(&models.AuditEvent{Metadata: models.ResourceMetadata{ID: eventID}, EventBytes: machine}, nil).Once()

		pii, err := svc.DecryptActorPII(ctx, eventID)
		require.NoError(t, err)
		assert.Nil(t, pii)
	})
}

func TestEraseUserPII(t *testing.T) {
	const kid = "88888888-8888-8888-8888-888888888888"

	expectTransaction := func(m *mocks, commit bool) {
		m.transactions.On("BeginTx", mock.Anything).Return(func(ctx context.Context) (context.Context, error) { return ctx, nil }).Once()
		m.transactions.On("RollbackTx", mock.Anything).Return(nil).Once()
		if commit {
			m.transactions.On("CommitTx", mock.Anything).Return(nil).Once()
		}
	}

	t.Run("refuses a caller without admin mode", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(false)

		_, err := svc.EraseUserPII(ctx, &EraseUserPIIInput{UserID: actorID, ErasureRef: "DSR-1"})
		assert.Equal(t, errors.EForbidden, errors.ErrorCode(err))
	})

	t.Run("rejects invalid input", func(t *testing.T) {
		for name, input := range map[string]*EraseUserPIIInput{
			"a user ID that isn't a record ID": {UserID: "not-a-uuid", ErasureRef: "DSR-1"},
			"no erasure ref":                   {UserID: actorID, ErasureRef: "  "},
			"an erasure ref that's too long":   {UserID: actorID, ErasureRef: strings.Repeat("x", audit.MaxErasureRefLength+1)},
		} {
			t.Run(name, func(t *testing.T) {
				svc, m, ctx := newTestService(t)
				m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)

				_, err := svc.EraseUserPII(ctx, input)
				assert.Equal(t, errors.EInvalid, errors.ErrorCode(err), err)
			})
		}
	})

	t.Run("counts the erasure ref's length in characters, not bytes", func(t *testing.T) {
		// As the proto and the user.audit_pii_erase schema do: this is 128 characters but 256 bytes.
		ref := strings.Repeat("é", audit.MaxErasureRefLength)

		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		expectTransaction(m, false)
		m.piiKeys.On("DestroyLiveKey", mock.Anything, actorID, ref).Return(nil, nil).Once()

		// Not found, so it passed validation.
		_, err := svc.EraseUserPII(ctx, &EraseUserPIIInput{UserID: actorID, ErasureRef: ref})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err), err)
	})

	t.Run("a user with no live key has nothing to erase", func(t *testing.T) {
		svc, m, ctx := newTestService(t)
		m.caller.On("IsAdminModeActivated", mock.Anything).Return(true)
		expectTransaction(m, false)
		m.piiKeys.On("DestroyLiveKey", mock.Anything, actorID, "DSR-1").Return(nil, nil).Once()

		_, err := svc.EraseUserPII(ctx, &EraseUserPIIInput{UserID: actorID, ErasureRef: "DSR-1"})
		assert.Equal(t, errors.ENotFound, errors.ErrorCode(err), err)
	})

	t.Run("destroys the key, clears the IPs and records user.audit_pii_erase in one transaction", func(t *testing.T) {
		svc, m, _ := newTestService(t)
		ctx := adminContext(m)
		expectTransaction(m, true)
		m.piiKeys.On("DestroyLiveKey", mock.Anything, actorID, "DSR-1").
			Return(&db.AuditPIIKey{ID: kid, UserID: actorID, DestroyedAt: ptr(time.Now())}, nil).Once()
		m.events.On("ClearActorIP", mock.Anything, actorID).Return(int64(3), nil).Once()

		// The event goes to the system log and names the key and the request, never the person.
		m.outbox.On("CreateOutboxEvent", mock.Anything, mock.MatchedBy(func(record *db.AuditOutboxEvent) bool {
			event, err := audit.ParseEvent(record.Payload)
			if err != nil || record.RootGroupID != nil {
				return false
			}
			details, err := audit.ParseDetails(event.DetailsSchema, event.Details)
			return err == nil && event.Action == audit.ActionUserAuditPIIErase && len(event.Targets) == 0 &&
				assert.ObjectsAreEqual(&audit.UserAuditPIIEraseDetails{KID: kid, ErasureRef: "DSR-1"}, details) &&
				!strings.Contains(string(record.Payload), actorID)
		})).Return(&db.AuditOutboxEvent{}, nil).Once()

		// The erasure ref is trimmed.
		result, err := svc.EraseUserPII(ctx, &EraseUserPIIInput{UserID: actorID, ErasureRef: " DSR-1 "})
		require.NoError(t, err)
		assert.Equal(t, &EraseUserPIIResult{KeyID: kid, ClearedIPCount: 3}, result)
	})
}
