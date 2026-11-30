package db

//go:generate go tool mockery --name AuditPIIKeys --inpackage --case underscore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/jackc/pgx/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/sqltag"
)

// AuditPIIKey is a user's audit PII data key. Its ID is the kid that the user's event envelopes record. It is never
// returned from the API, so it isn't a model; only the audit package reads it.
type AuditPIIKey struct {
	CreationTimestamp *time.Time
	// DestroyedAt is when an erasure destroyed the key, or nil for the user's live key.
	DestroyedAt *time.Time
	ID          string
	UserID      string
	// IntermediateDataKeyID is the intermediate data key that encrypted WrappedDEK.
	IntermediateDataKeyID string
	// WrappedDEK is the data key encrypted under the intermediate data key, or nil once the key is destroyed.
	WrappedDEK []byte
}

// AuditPIIKeys encapsulates access to the audit_pii_keys table, which holds the per-user keys that encrypt user
// actors' personal data in audit events.
type AuditPIIKeys interface {
	// GetLiveKeys returns the live key of each of the given users that has one.
	GetLiveKeys(ctx context.Context, userIDs []string) ([]AuditPIIKey, error)
	// GetKeyByID returns the key with the given ID, destroyed or not, or nil if it doesn't exist.
	GetKeyByID(ctx context.Context, id string) (*AuditPIIKey, error)
	// CreateKey inserts a live key for key.UserID. It fails with EConflict, and inserts nothing, when the user
	// already has a live key, as when another log worker created it first. The conflict doesn't abort the caller's
	// transaction, so a log worker can read the winner's key and go on sealing its batch.
	CreateKey(ctx context.Context, key *AuditPIIKey) (*AuditPIIKey, error)
	// DestroyLiveKey destroys the user's live key for an erasure: its data key is cleared, so the user's envelopes
	// can no longer be decrypted, and erasureRef records the request. It returns the destroyed key, or nil when the
	// user has no live key.
	DestroyLiveKey(ctx context.Context, userID string, erasureRef string) (*AuditPIIKey, error)
}

type auditPIIKeys struct {
	dbClient *Client
}

var auditPIIKeyFieldList = []interface{}{
	"id", "created_at", "user_id", "intermediate_data_key_id", "wrapped_dek", "destroyed_at",
}

// Intentional convention exception: this insert, and createIntermediateDataKeySQL, are written out instead of built
// with goqu.
//
// A key insert can lose a race (two log workers creating a new user's key, or two instances creating an
// intermediate data key), and the loser must go on to read the winner's key. A caught unique violation won't do, since
// it aborts the caller's transaction, which for CreateKey is the log worker's sequencing transaction. So the inserts
// skip the conflict with ON CONFLICT DO NOTHING and return no row.
//
// They name the partial unique index's columns and predicate as the conflict target, which goqu can't write: its
// DoNothing renders a bare ON CONFLICT DO NOTHING, and it writes a target only for DoUpdate. The target matters for
// two reasons:
//   - If the index is missing, Postgres refuses the insert, since no index matches the target. A bare DO NOTHING
//     would insert, and a user could get two live keys.
//   - No other conflict is skipped. A bare DO NOTHING would also skip a conflict on any unique index added later,
//     which the callers would report as a key that disappeared after it was created.
var createAuditPIIKeySQL = "INSERT INTO audit_pii_keys (id, created_at, user_id, intermediate_data_key_id, wrapped_dek) " +
	"VALUES ($1, $2, $3, $4, $5) " +
	"ON CONFLICT (user_id) WHERE destroyed_at IS NULL DO NOTHING " +
	"RETURNING " + columnList(auditPIIKeyFieldList)

// columnList joins a field list of plain column names for a written-out statement.
func columnList(fields []interface{}) string {
	columns := make([]string, len(fields))
	for i, field := range fields {
		columns[i] = fmt.Sprint(field)
	}
	return strings.Join(columns, ", ")
}

// NewAuditPIIKeys returns an instance of the AuditPIIKeys interface.
func NewAuditPIIKeys(dbClient *Client) AuditPIIKeys {
	return &auditPIIKeys{dbClient: dbClient}
}

func (a *auditPIIKeys) GetLiveKeys(ctx context.Context, userIDs []string) ([]AuditPIIKey, error) {
	ctx, span := tracer.Start(ctx, "db.GetLiveKeys")
	defer span.End()

	if len(userIDs) == 0 {
		return []AuditPIIKey{}, nil
	}

	return a.getKeys(ctx, "auditPIIKeys.GetLiveKeys", goqu.And(
		goqu.I("user_id").In(userIDs),
		goqu.I("destroyed_at").IsNull(),
	))
}

func (a *auditPIIKeys) GetKeyByID(ctx context.Context, id string) (*AuditPIIKey, error) {
	ctx, span := tracer.Start(ctx, "db.GetKeyByID")
	defer span.End()

	sql, args, err := toSQLWithTag("auditPIIKeys.GetKeyByID", dialect.From(goqu.T("audit_pii_keys")).
		Prepared(true).
		Select(auditPIIKeyFieldList...).
		Where(goqu.Ex{"id": id}))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	key, err := scanAuditPIIKey(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		if pgErr := asPgError(err); pgErr != nil && isInvalidIDViolation(pgErr) {
			return nil, ErrInvalidID
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return key, nil
}

func (a *auditPIIKeys) CreateKey(ctx context.Context, key *AuditPIIKey) (*AuditPIIKey, error) {
	ctx, span := tracer.Start(ctx, "db.CreateKey")
	defer span.End()

	sql := sqltag.Inject("auditPIIKeys.CreateKey", createAuditPIIKeySQL)

	created, err := scanAuditPIIKey(a.dbClient.getConnection(ctx).QueryRow(ctx, sql,
		newResourceID(), currentTime(), key.UserID, key.IntermediateDataKeyID, key.WrappedDEK))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errors.New("user %s already has a live audit PII key", key.UserID,
				errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return created, nil
}

func (a *auditPIIKeys) DestroyLiveKey(ctx context.Context, userID string, erasureRef string) (*AuditPIIKey, error) {
	ctx, span := tracer.Start(ctx, "db.DestroyLiveKey")
	defer span.End()

	sql, args, err := toSQLWithTag("auditPIIKeys.DestroyLiveKey", dialect.Update("audit_pii_keys").
		Prepared(true).
		Set(goqu.Record{"wrapped_dek": nil, "destroyed_at": currentTime(), "erasure_ref": erasureRef}).
		Where(goqu.Ex{"user_id": userID}, goqu.I("destroyed_at").IsNull()).
		Returning(auditPIIKeyFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	key, err := scanAuditPIIKey(a.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return key, nil
}

func (a *auditPIIKeys) getKeys(ctx context.Context, tag string, where goqu.Expression) ([]AuditPIIKey, error) {
	sql, args, err := toSQLWithTag(tag, dialect.From(goqu.T("audit_pii_keys")).
		Prepared(true).
		Select(auditPIIKeyFieldList...).
		Where(where))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL")
	}

	rows, err := a.dbClient.getConnection(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query")
	}
	defer rows.Close()

	keys := []AuditPIIKey{}
	for rows.Next() {
		key, sErr := scanAuditPIIKey(rows)
		if sErr != nil {
			return nil, errors.Wrap(sErr, "failed to scan row")
		}
		keys = append(keys, *key)
	}

	if err = rows.Err(); err != nil {
		return nil, errors.Wrap(err, "failed to iterate rows")
	}

	return keys, nil
}

func scanAuditPIIKey(row scanner) (*AuditPIIKey, error) {
	key := &AuditPIIKey{}
	if err := row.Scan(
		&key.ID,
		&key.CreationTimestamp,
		&key.UserID,
		&key.IntermediateDataKeyID,
		&key.WrappedDEK,
		&key.DestroyedAt,
	); err != nil {
		return nil, err
	}
	return key, nil
}
