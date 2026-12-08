// Package audittest stubs the database writes audit.CreateAuditEvent makes, for tests of code that records
// audit events.
package audittest

import (
	"context"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/core/audit"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
)

// testingT is the part of testing.T the mocks need.
type testingT interface {
	mock.TestingT
	Cleanup(func())
}

// Recorder holds the audit events and activity events written through a stubbed database client.
type Recorder struct {
	mu       sync.Mutex
	events   []*audit.Event
	activity []*models.ActivityEvent
}

// Events returns the audit events written so far, in order.
func (r *Recorder) Events() []*audit.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*audit.Event{}, r.events...)
}

// Actions returns the actions of the audit events written so far, in order.
func (r *Recorder) Actions() []audit.Action {
	actions := []audit.Action{}
	for _, event := range r.Events() {
		actions = append(actions, event.Action)
	}
	return actions
}

// Event returns the first audit event written for the action, or nil.
func (r *Recorder) Event(action audit.Action) *audit.Event {
	for _, event := range r.Events() {
		if event.Action == action {
			return event
		}
	}
	return nil
}

// ActivityEvents returns the activity events written so far, in order.
func (r *Recorder) ActivityEvents() []*models.ActivityEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*models.ActivityEvent{}, r.activity...)
}

// GroupID returns the record ID the stub gives the group or workspace at path, a UUID derived from the path.
func GroupID(path string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("tharsis-audittest:"+path)).String()
}

// Stub makes audit.CreateAuditEvent succeed on dbClient and records what it writes; every namespace path resolves,
// with GroupID IDs. Its expectations are optional and added last, so a test's own still match first.
func Stub(t testingT, dbClient *db.Client) *Recorder {
	recorder := &Recorder{}

	namespaces, ok := dbClient.Namespaces.(*db.MockNamespaces)
	if dbClient.Namespaces == nil {
		namespaces, ok = db.NewMockNamespaces(t), true
		dbClient.Namespaces = namespaces
	}
	if ok {
		namespaces.On("GetNamespaceLineage", mock.Anything, mock.Anything).Return(
			func(_ context.Context, path string) ([]db.NamespaceRef, error) {
				return lineage(path), nil
			}).Maybe()
	}

	outbox, ok := dbClient.AuditEventOutbox.(*db.MockAuditEventOutbox)
	if dbClient.AuditEventOutbox == nil {
		outbox, ok = db.NewMockAuditEventOutbox(t), true
		dbClient.AuditEventOutbox = outbox
	}
	if ok {
		outbox.On("CreateOutboxEvent", mock.Anything, mock.Anything).Return(
			func(_ context.Context, record *db.AuditOutboxEvent) (*db.AuditOutboxEvent, error) {
				event, err := audit.ParseEvent(record.Payload)
				if err != nil {
					return nil, err
				}
				recorder.mu.Lock()
				recorder.events = append(recorder.events, event)
				recorder.mu.Unlock()
				return record, nil
			}).Maybe()
	}

	activity, ok := dbClient.ActivityEvents.(*db.MockActivityEvents)
	if dbClient.ActivityEvents == nil {
		activity, ok = db.NewMockActivityEvents(t), true
		dbClient.ActivityEvents = activity
	}
	if ok {
		activity.On("CreateActivityEvent", mock.Anything, mock.Anything).Return(
			func(_ context.Context, event *models.ActivityEvent) (*models.ActivityEvent, error) {
				recorder.mu.Lock()
				recorder.activity = append(recorder.activity, event)
				recorder.mu.Unlock()
				return event, nil
			}).Maybe()
	}

	return recorder
}

// lineage returns a lineage of groups for every prefix of path.
func lineage(path string) []db.NamespaceRef {
	segments := strings.Split(path, "/")
	refs := make([]db.NamespaceRef, len(segments))
	for i := range segments {
		prefix := strings.Join(segments[:i+1], "/")
		id := GroupID(prefix)
		refs[i] = db.NamespaceRef{ID: "ns-" + id, Path: prefix, GroupID: &id}
	}
	return refs
}
