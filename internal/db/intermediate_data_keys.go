package db

//go:generate go tool mockery --name IntermediateDataKeys --inpackage --case underscore

import (
	"context"
	"time"

	"github.com/doug-martin/goqu/v9"
	"github.com/jackc/pgx/v5"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/sqltag"
)

// IntermediateDataKeyUsage names what an intermediate data key encrypts. Each usage has its own active key.
type IntermediateDataKeyUsage string

// IntermediateDataKeyUsage constants
const (
	// IntermediateDataKeyUsageAuditPII encrypts the per-user keys of audit actors' personal data.
	IntermediateDataKeyUsageAuditPII IntermediateDataKeyUsage = "audit_pii"
)

// IntermediateDataKey is a key, encrypted by the secret manager plugin, that encrypts a usage's data keys. It is never
// returned from the API, so it isn't a model.
type IntermediateDataKey struct {
	CreationTimestamp *time.Time
	// RetiredAt is when a newer key replaced this one, or nil for the usage's active key.
	RetiredAt *time.Time
	ID        string
	KeyUsage  IntermediateDataKeyUsage
	// WrappedKey is the key encrypted by the secret manager plugin.
	WrappedKey []byte
	// PluginType is the secret manager plugin that encrypted WrappedKey, empty for none, which stores it
	// unencrypted.
	PluginType string
}

// IntermediateDataKeys encapsulates access to the intermediate_data_keys table.
type IntermediateDataKeys interface {
	// GetActiveIntermediateDataKey returns the usage's active key, or nil if none has been created.
	GetActiveIntermediateDataKey(ctx context.Context, keyUsage IntermediateDataKeyUsage) (*IntermediateDataKey, error)
	// CreateIntermediateDataKey inserts an active key for key.KeyUsage. It fails with EConflict, and inserts nothing,
	// when the usage already has one, as when another instance created it first. The conflict doesn't abort the
	// caller's transaction.
	CreateIntermediateDataKey(ctx context.Context, key *IntermediateDataKey) (*IntermediateDataKey, error)
	// RewrapIntermediateDataKey replaces the key's wrapped key and plugin type, as when it is moved from the none plugin
	// to a configured one, if it is still wrapped by fromPluginType. It returns nil, and changes nothing, when it
	// isn't, as when another instance moved it first.
	RewrapIntermediateDataKey(ctx context.Context, key *IntermediateDataKey, fromPluginType string) (*IntermediateDataKey, error)
}

type intermediateDataKeys struct {
	dbClient *Client
}

var intermediateDataKeyFieldList = []interface{}{"id", "created_at", "key_usage", "wrapped_key", "plugin_type", "retired_at"}

// Written out instead of built with goqu, for the reasons given above createAuditPIIKeySQL: the insert names the
// partial unique index as its conflict target, so losing the race to create the key returns no row instead of
// aborting the caller's transaction.
var createIntermediateDataKeySQL = "INSERT INTO intermediate_data_keys (id, created_at, key_usage, wrapped_key, plugin_type) " +
	"VALUES ($1, $2, $3, $4, $5) " +
	"ON CONFLICT (key_usage) WHERE retired_at IS NULL DO NOTHING " +
	"RETURNING " + columnList(intermediateDataKeyFieldList)

// NewIntermediateDataKeys returns an instance of the IntermediateDataKeys interface.
func NewIntermediateDataKeys(dbClient *Client) IntermediateDataKeys {
	return &intermediateDataKeys{dbClient: dbClient}
}

func (i *intermediateDataKeys) GetActiveIntermediateDataKey(ctx context.Context, keyUsage IntermediateDataKeyUsage) (*IntermediateDataKey, error) {
	ctx, span := tracer.Start(ctx, "db.GetActiveIntermediateDataKey")
	defer span.End()

	sql, args, err := toSQLWithTag("intermediateDataKeys.GetActiveIntermediateDataKey", dialect.From(goqu.T("intermediate_data_keys")).
		Prepared(true).
		Select(intermediateDataKeyFieldList...).
		Where(goqu.Ex{"key_usage": string(keyUsage)}, goqu.I("retired_at").IsNull()))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	key, err := scanIntermediateDataKey(i.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return key, nil
}

func (i *intermediateDataKeys) CreateIntermediateDataKey(ctx context.Context, key *IntermediateDataKey) (*IntermediateDataKey, error) {
	ctx, span := tracer.Start(ctx, "db.CreateIntermediateDataKey")
	defer span.End()

	sql := sqltag.Inject("intermediateDataKeys.CreateIntermediateDataKey", createIntermediateDataKeySQL)

	created, err := scanIntermediateDataKey(i.dbClient.getConnection(ctx).QueryRow(ctx, sql,
		newResourceID(), currentTime(), string(key.KeyUsage), key.WrappedKey, key.PluginType))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, errors.New("an active %s intermediate data key already exists", key.KeyUsage,
				errors.WithErrorCode(errors.EConflict), errors.WithSpan(span))
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return created, nil
}

func (i *intermediateDataKeys) RewrapIntermediateDataKey(ctx context.Context, key *IntermediateDataKey, fromPluginType string) (*IntermediateDataKey, error) {
	ctx, span := tracer.Start(ctx, "db.RewrapIntermediateDataKey")
	defer span.End()

	sql, args, err := toSQLWithTag("intermediateDataKeys.RewrapIntermediateDataKey", dialect.Update("intermediate_data_keys").
		Prepared(true).
		Set(goqu.Record{"wrapped_key": key.WrappedKey, "plugin_type": key.PluginType}).
		Where(goqu.Ex{"id": key.ID, "plugin_type": fromPluginType}).
		Returning(intermediateDataKeyFieldList...))
	if err != nil {
		return nil, errors.Wrap(err, "failed to generate SQL", errors.WithSpan(span))
	}

	updated, err := scanIntermediateDataKey(i.dbClient.getConnection(ctx).QueryRow(ctx, sql, args...))
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, errors.Wrap(err, "failed to execute query", errors.WithSpan(span))
	}

	return updated, nil
}

func scanIntermediateDataKey(row scanner) (*IntermediateDataKey, error) {
	key := &IntermediateDataKey{}
	var keyUsage string
	if err := row.Scan(&key.ID, &key.CreationTimestamp, &keyUsage, &key.WrappedKey, &key.PluginType, &key.RetiredAt); err != nil {
		return nil, err
	}
	key.KeyUsage = IntermediateDataKeyUsage(keyUsage)
	return key, nil
}
