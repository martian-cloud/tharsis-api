package resolver

import (
	"context"

	"github.com/graph-gophers/dataloader"
	graphql "github.com/graph-gophers/graphql-go"

	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/api/graphql/loader"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/models"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
)

// AuditLogResolver resolves an audit log.
type AuditLogResolver struct {
	log *models.AuditLog
}

// ID resolver
func (r *AuditLogResolver) ID() graphql.ID {
	return graphql.ID(r.log.GetGlobalID())
}

// Metadata resolver
func (r *AuditLogResolver) Metadata() *MetadataResolver {
	return &MetadataResolver{metadata: &r.log.Metadata}
}

// RootGroup resolves the root group the log belongs to. It is null for the system log, and when the group has
// been deleted or the caller can't view it.
func (r *AuditLogResolver) RootGroup(ctx context.Context) (*GroupResolver, error) {
	if r.log.RootGroupID == nil {
		return nil, nil
	}

	group, err := loadGroup(ctx, *r.log.RootGroupID)
	if err != nil {
		return nil, nilIfNotFoundOrForbidden(err)
	}

	return &GroupResolver{group: group}, nil
}

// SystemLog resolver
func (r *AuditLogResolver) SystemLog() bool {
	return r.log.IsSystemLog()
}

// Size resolver
func (r *AuditLogResolver) Size() Int64 {
	return Int64(r.log.Size)
}

// LastSequencedAt resolver
func (r *AuditLogResolver) LastSequencedAt() *graphql.Time {
	if r.log.LastSequencedAt == nil {
		return nil
	}
	return &graphql.Time{Time: *r.log.LastSequencedAt}
}

// PublishedSize resolver
func (r *AuditLogResolver) PublishedSize() Int64 {
	return Int64(r.log.PublishedSize)
}

// PublishedAt resolver
func (r *AuditLogResolver) PublishedAt() *graphql.Time {
	if r.log.PublishedAt == nil {
		return nil
	}
	return &graphql.Time{Time: *r.log.PublishedAt}
}

// ClosedAt resolver
func (r *AuditLogResolver) ClosedAt() *graphql.Time {
	if r.log.ClosedAt == nil {
		return nil
	}
	return &graphql.Time{Time: *r.log.ClosedAt}
}

/* Audit log loader */

const auditLogLoaderKey = "auditLog"

// RegisterAuditLogLoader registers an audit log loader function. A page of events is usually in one log, and every
// log is loaded at most once per request.
func RegisterAuditLogLoader(collection *loader.Collection) {
	collection.Register(auditLogLoaderKey, auditLogBatchFunc)
}

// queueAuditLog adds an audit log to the data loader's next batch and returns a function that waits for it, so
// several can be queued before waiting and go in one batch.
func queueAuditLog(ctx context.Context, id string) func() (*models.AuditLog, error) {
	ldr, err := loader.Extract(ctx, auditLogLoaderKey)
	if err != nil {
		return func() (*models.AuditLog, error) { return nil, err }
	}

	thunk := ldr.Load(ctx, dataloader.StringKey(id))
	return func() (*models.AuditLog, error) {
		data, err := thunk()
		if err != nil {
			return nil, err
		}

		log, ok := data.(models.AuditLog)
		if !ok {
			return nil, errors.New("Wrong type")
		}

		return &log, nil
	}
}

func loadAuditLog(ctx context.Context, id string) (*models.AuditLog, error) {
	return queueAuditLog(ctx, id)()
}

// auditLogBatchFunc loads the batch's logs in one query. A log the caller can't view is left out, so it loads as
// not found.
func auditLogBatchFunc(ctx context.Context, ids []string) (loader.DataBatch, error) {
	logs, err := getServiceCatalog(ctx).AuditEventService.GetAuditLogsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	batch := loader.DataBatch{}
	for _, log := range logs {
		batch[log.Metadata.ID] = log
	}

	return batch, nil
}
