package eventhandlers

import (
	"context"
	"testing"
	"time"

	"github.com/aws/smithy-go/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/run/engine/types"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
)

const (
	assessTestRunID       = "run-1"
	assessTestWorkspaceID = "ws-1"
	assessTestMinInterval = time.Hour
)

func TestAssessmentRunHandler_HandleRunChanges_NoOpCases(t *testing.T) {
	type testCase struct {
		name string
		run  *models.Run
	}

	testCases := []testCase{
		{
			name: "incomplete run is ignored",
			run: &models.Run{
				Metadata:        models.ResourceMetadata{ID: assessTestRunID},
				WorkspaceID:     assessTestWorkspaceID,
				IsAssessmentRun: true,
				Status:          models.RunPlanning,
			},
		},
		{
			name: "completed speculative non-assessment run is ignored",
			run: &models.Run{
				Metadata:        models.ResourceMetadata{ID: assessTestRunID},
				WorkspaceID:     assessTestWorkspaceID,
				IsAssessmentRun: false,
				Apply:           nil, // speculative
				Status:          models.RunPlannedAndFinished,
			},
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			logr, _ := logger.NewForTest()
			// No db sub-clients should be touched for these no-op cases.
			dbClient := &db.Client{WorkspaceAssessments: db.NewMockWorkspaceAssessments(t)}
			handler := NewAssessmentRunHandler(logr, dbClient, assessTestMinInterval)

			require.NoError(t, handler.HandleRunChanges(context.Background(), []types.RunChange{{Run: test.run}}))
		})
	}
}

func TestAssessmentRunHandler_AssessmentRun_DriftUpdates(t *testing.T) {
	type testCase struct {
		name string
		// run plan summary drift count + final status.
		resourceDrift int32
		runStatus     models.RunStatus
		// existing assessment state.
		assessmentHasDrift bool
		// expectations.
		expectHasDrift             bool
		expectRequiresNotification bool
		expectRunIDSet             bool
	}

	testCases := []testCase{
		{
			name:                       "newly drifted increments and requires notification",
			resourceDrift:              3,
			runStatus:                  models.RunPlannedAndFinished,
			assessmentHasDrift:         false,
			expectHasDrift:             true,
			expectRequiresNotification: true,
			expectRunIDSet:             true,
		},
		{
			name:                       "still drifted does not require notification",
			resourceDrift:              2,
			runStatus:                  models.RunPlannedAndFinished,
			assessmentHasDrift:         true,
			expectHasDrift:             true,
			expectRequiresNotification: false,
			expectRunIDSet:             true,
		},
		{
			name:                       "drift cleared sets has-drift false",
			resourceDrift:              0,
			runStatus:                  models.RunPlannedAndFinished,
			assessmentHasDrift:         true,
			expectHasDrift:             false,
			expectRequiresNotification: false,
			expectRunIDSet:             true,
		},
		{
			name: "errored assessment run retains the previous verdict and links the run",
			// Not RunPlannedAndFinished: the run produced no fresh verdict, so the recorded drift is
			// left as it was rather than cleared -- reporting the workspace as clean because the
			// assessment could not complete would be a false negative. The errored run is still
			// linked, which is what says this attempt produced no result.
			resourceDrift:              5,
			runStatus:                  models.RunErrored,
			assessmentHasDrift:         true,
			expectHasDrift:             true,
			expectRequiresNotification: false,
			expectRunIDSet:             true,
		},
		{
			// The mirror of the case above: a failed run must not invent a verdict either.
			name:                       "errored assessment run leaves an undrifted workspace undrifted",
			resourceDrift:              5,
			runStatus:                  models.RunErrored,
			assessmentHasDrift:         false,
			expectHasDrift:             false,
			expectRequiresNotification: false,
			expectRunIDSet:             true,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			logr, _ := logger.NewForTest()

			assessment := &models.WorkspaceAssessment{
				Metadata: models.ResourceMetadata{ID: "assess-1"},
				HasDrift: test.assessmentHasDrift,
			}

			mockAssess := db.NewMockWorkspaceAssessments(t)
			mockAssess.On("GetWorkspaceAssessmentByWorkspaceID", mock.Anything, assessTestWorkspaceID).
				Return(assessment, nil)
			mockAssess.On("UpdateWorkspaceAssessment", mock.Anything, mock.MatchedBy(func(a *models.WorkspaceAssessment) bool {
				if a.HasDrift != test.expectHasDrift {
					return false
				}
				if a.RequiresNotification != test.expectRequiresNotification {
					return false
				}
				if test.expectRunIDSet && (a.RunID == nil || *a.RunID != assessTestRunID) {
					return false
				}
				// CompletedAtTimestamp is always stamped, and AvailableAtTimestamp is stamped
				// to the base interval for both outcomes here -- neither a successful nor a
				// failed-during-planning run is backed off, since a run was created either way.
				if a.CompletedAtTimestamp == nil || a.AvailableAtTimestamp == nil {
					return false
				}
				return a.AvailableAtTimestamp.Sub(*a.CompletedAtTimestamp) == assessTestMinInterval
			})).Return(assessment, nil)

			dbClient := &db.Client{WorkspaceAssessments: mockAssess}
			handler := NewAssessmentRunHandler(logr, dbClient, assessTestMinInterval)

			run := &models.Run{
				Metadata:        models.ResourceMetadata{ID: assessTestRunID},
				WorkspaceID:     assessTestWorkspaceID,
				IsAssessmentRun: true,
				Status:          test.runStatus,
				Plan:            models.Plan{Summary: models.PlanSummary{ResourceDrift: test.resourceDrift}},
			}

			require.NoError(t, handler.HandleRunChanges(context.Background(), []types.RunChange{{Run: run}}))
			mockAssess.AssertExpectations(t)
		})
	}
}

func TestAssessmentRunHandler_AssessmentRun_MissingAssessmentRecord(t *testing.T) {
	logr, observed := logger.NewForTest()

	mockAssess := db.NewMockWorkspaceAssessments(t)
	mockAssess.On("GetWorkspaceAssessmentByWorkspaceID", mock.Anything, assessTestWorkspaceID).
		Return(nil, nil)
	// UpdateWorkspaceAssessment must not be called when the record is missing.

	dbClient := &db.Client{WorkspaceAssessments: mockAssess}
	handler := NewAssessmentRunHandler(logr, dbClient, assessTestMinInterval)

	run := &models.Run{
		Metadata:        models.ResourceMetadata{ID: assessTestRunID},
		WorkspaceID:     assessTestWorkspaceID,
		IsAssessmentRun: true,
		Status:          models.RunPlannedAndFinished,
	}

	require.NoError(t, handler.HandleRunChanges(context.Background(), []types.RunChange{{Run: run}}))

	// Expected race with invalidateStaleAssessment (a concurrent regular run deleted the record
	// first), not a fault -- informational, not an error-level log.
	require.Equal(t, 1, observed.Len(), "a missing assessment record should still be logged")
	assert.Equal(t, zapcore.InfoLevel, observed.All()[0].Level)
}

func TestAssessmentRunHandler_RegularRun_InvalidateStaleAssessment(t *testing.T) {
	type testCase struct {
		name string
		// existing assessment; nil means none recorded.
		assessment *models.WorkspaceAssessment
		// workspace returned (nil = not found).
		workspace *models.Workspace
		// expectations
		expectGetWorkspace bool
		expectGetStateVer  bool
		stateVersion       *models.StateVersion
		expectDelete       bool
	}

	assessment := &models.WorkspaceAssessment{Metadata: models.ResourceMetadata{ID: "assess-1"}}

	testCases := []testCase{
		{
			name:               "no assessment recorded does nothing",
			assessment:         nil,
			expectGetWorkspace: false,
		},
		{
			name:               "workspace without current state version is left alone",
			assessment:         assessment,
			workspace:          &models.Workspace{CurrentStateVersionID: ""},
			expectGetWorkspace: true,
		},
		{
			name:               "state version produced by this run invalidates assessment",
			assessment:         assessment,
			workspace:          &models.Workspace{CurrentStateVersionID: "sv-1"},
			expectGetWorkspace: true,
			expectGetStateVer:  true,
			stateVersion:       &models.StateVersion{RunID: ptr.String(assessTestRunID)},
			expectDelete:       true,
		},
		{
			name:               "state version produced by a different run is kept",
			assessment:         assessment,
			workspace:          &models.Workspace{CurrentStateVersionID: "sv-1"},
			expectGetWorkspace: true,
			expectGetStateVer:  true,
			stateVersion:       &models.StateVersion{RunID: ptr.String("other-run")},
			expectDelete:       false,
		},
		{
			name:               "missing state version is a no-op",
			assessment:         assessment,
			workspace:          &models.Workspace{CurrentStateVersionID: "sv-1"},
			expectGetWorkspace: true,
			expectGetStateVer:  true,
			stateVersion:       nil,
			expectDelete:       false,
		},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			logr, _ := logger.NewForTest()

			mockAssess := db.NewMockWorkspaceAssessments(t)
			mockAssess.On("GetWorkspaceAssessmentByWorkspaceID", mock.Anything, assessTestWorkspaceID).
				Return(test.assessment, nil)

			mockWS := db.NewMockWorkspaces(t)
			mockSV := db.NewMockStateVersions(t)

			if test.expectGetWorkspace {
				mockWS.On("GetWorkspaceByID", mock.Anything, assessTestWorkspaceID).Return(test.workspace, nil)
			}
			if test.expectGetStateVer {
				mockSV.On("GetStateVersionByID", mock.Anything, "sv-1").Return(test.stateVersion, nil)
			}
			if test.expectDelete {
				mockAssess.On("DeleteWorkspaceAssessment", mock.Anything, test.assessment).Return(nil)
			}

			dbClient := &db.Client{
				WorkspaceAssessments: mockAssess,
				Workspaces:           mockWS,
				StateVersions:        mockSV,
			}
			handler := NewAssessmentRunHandler(logr, dbClient, assessTestMinInterval)

			// Non-assessment, non-speculative, completed run.
			run := &models.Run{
				Metadata:        models.ResourceMetadata{ID: assessTestRunID},
				WorkspaceID:     assessTestWorkspaceID,
				IsAssessmentRun: false,
				Apply:           &models.Apply{},
				Status:          models.RunApplied,
			}

			require.NoError(t, handler.HandleRunChanges(context.Background(), []types.RunChange{{Run: run}}))
			mockAssess.AssertExpectations(t)
			mockWS.AssertExpectations(t)
			mockSV.AssertExpectations(t)
		})
	}
}
