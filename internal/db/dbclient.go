package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/avast/retry-go"
	"github.com/doug-martin/goqu/v9"
	_ "github.com/doug-martin/goqu/v9/dialect/postgres" // Register Postgres dialect
	"github.com/golang-migrate/migrate/v4"
	"github.com/google/uuid"
	"github.com/jackc/pgerrcode"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/metric"
	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/sqltag"
)

const initialResourceVersion int = 1

// dbTxStartUTC is the database clock at the start of the transaction (now()) as a UTC TIMESTAMP (WITHOUT TIME
// ZONE), matching how timestamps are stored. Times compared across instances, such as lease expiry, are measured
// on it rather than on API instance clocks so instances with skewed clocks agree.
const dbTxStartUTC = "(now() AT TIME ZONE 'UTC')"

// dbClockNowUTC is like dbTxStartUTC, but it reads the clock when the expression is evaluated (clock_timestamp())
// rather than at the start of the transaction (now()). Use it where a timestamp must be ordered against
// other transactions' reads, such as audit log sequencing.
const dbClockNowUTC = "(clock_timestamp() AT TIME ZONE 'UTC')"

// Key type is used for attaching state to the context
type key string

func (k key) String() string {
	return fmt.Sprintf("gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/internal/db/dbclient %s", string(k))
}

const (
	txKey key = "tx"
)

var (
	// ErrOptimisticLockError is used for optimistic lock exceptions
	ErrOptimisticLockError = te.New(
		"resource version does not match specified version",
		te.WithErrorCode(te.EOptimisticLock),
	)
	// ErrInvalidID is used for invalid resource UUIDs
	ErrInvalidID = te.New(
		"invalid id: the id must be a valid uuid",
		te.WithErrorCode(te.EInvalid),
	)
)

var (
	metadataFieldList = []interface{}{"id", "created_at", "updated_at", "version"}
	dialect           = goqu.Dialect("postgres")
)

// optimisticLockErrors counts the optimistic lock errors RetryOnOLE gets, including the last one when it runs
// out of attempts.
var optimisticLockErrors = metric.NewCounter("db_optimistic_lock_retry_errors_total", "Number of optimistic lock errors in RetryOnOLE.")

// RetryOnOLEOption is used to configure the retry on optimistic lock error behavior
type RetryOnOLEOption func(*retryOnOLEOptions)

// WithRetryOnOLEAttempts sets the number of attempts to retry on optimistic lock error
func WithRetryOnOLEAttempts(attempts uint) func(*retryOnOLEOptions) {
	return func(o *retryOnOLEOptions) {
		o.attempts = attempts
	}
}

type retryOnOLEOptions struct {
	attempts uint
	delay    time.Duration
}

// connection is used to represent a DB connection
type connection interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, optionsAndArgs ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, optionsAndArgs ...any) pgx.Row
}

// Client acts as a facade for the database
type Client struct {
	conn                             *pgxpool.Pool
	logger                           logger.Logger
	Announcements                    Announcements
	AsymSigningKeys                  AsymSigningKeys
	Events                           Events
	Groups                           Groups
	Runs                             Runs
	Jobs                             Jobs
	ConfigurationVersions            ConfigurationVersions
	StateVersionOutputs              StateVersionOutputs
	LockedTerraformProviders         LockedTerraformProviders
	Workspaces                       Workspaces
	StateVersions                    StateVersions
	ManagedIdentities                ManagedIdentities
	ServiceAccounts                  ServiceAccounts
	Users                            Users
	NamespaceMemberships             NamespaceMemberships
	Teams                            Teams
	TeamMembers                      TeamMembers
	Transactions                     Transactions
	Variables                        Variables
	VariableVersions                 VariableVersions
	TerraformProviders               TerraformProviders
	TerraformProviderVersions        TerraformProviderVersions
	TerraformProviderPlatforms       TerraformProviderPlatforms
	TerraformProviderDocItems        TerraformProviderDocItems
	TerraformModules                 TerraformModules
	TerraformModuleVersions          TerraformModuleVersions
	TerraformModuleAttestations      TerraformModuleAttestations
	Packages                         Packages
	PackageVersions                  PackageVersions
	Policies                         Policies
	RunGates                         RunGates
	RunGateApprovals                 RunGateApprovals
	GPGKeys                          GPGKeys
	SCIMTokens                       SCIMTokens
	VCSProviders                     VCSProviders
	WorkspaceVCSProviderLinks        WorkspaceVCSProviderLinks
	WorkspaceAssessments             WorkspaceAssessments
	ActivityEvents                   ActivityEvents
	AuditLogs                        AuditLogs
	AuditEventOutbox                 AuditEventOutbox
	AuditEvents                      AuditEvents
	Partitions                       Partitions
	AuditPIIKeys                     AuditPIIKeys
	IntermediateDataKeys             IntermediateDataKeys
	VCSEvents                        VCSEvents
	Roles                            Roles
	Runners                          Runners
	ResourceLimits                   ResourceLimits
	TerraformProviderVersionMirrors  TerraformProviderVersionMirrors
	TerraformProviderPlatformMirrors TerraformProviderPlatformMirrors
	MaintenanceModes                 MaintenanceModes
	LogStreams                       LogStreams
	LogStreamChunks                  LogStreamChunks
	RunnerSessions                   RunnerSessions
	UserSessions                     UserSessions
	SchemaMigrations                 SchemaMigrations
	NotificationPreferences          NotificationPreferences
	FederatedRegistries              FederatedRegistries
	NamespaceFavorites               NamespaceFavorites
	AgentSessions                    AgentSessions
	AgentSessionRuns                 AgentSessionRuns
	AgentSessionMessages             AgentSessionMessages
	AgentCreditQuotas                AgentCreditQuotas
	WorkItemsQueue                   WorkItemsQueue
	ObjectStoreRefs                  ObjectStoreRefs
	CleanupPolicies                  CleanupPolicies
	WorkspaceRoleBindings            WorkspaceRoleBindings
	Namespaces                       Namespaces
	EmailOutboxItems                 EmailOutboxItems
	EmailRecipients                  EmailRecipients
	EmailSuppressions                EmailSuppressions
}

// NewClient creates a new Client
func NewClient(
	ctx context.Context,
	dbHost string,
	dbPort int,
	dbName string,
	dbSslMode string,
	dbUsername string,
	dbPassword string,
	dbMaxConnections int,
	dbAutoMigrateEnabled bool,
	logger logger.Logger,
) (*Client, error) {
	dbURI := fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=%s", dbUsername, dbPassword, dbHost, dbPort, dbName, dbSslMode)

	cfg, err := pgxpool.ParseConfig(dbURI)
	if err != nil {
		return nil, fmt.Errorf("failed to parse db connection URI: %w", err)
	}

	if dbMaxConnections != 0 {
		cfg.MaxConns = int32(dbMaxConnections)
	}

	// Record per-query Prometheus metrics for every query, on pooled connections
	// and transactions alike. See instrumentation.go.
	cfg.ConnConfig.Tracer = queryMetricsTracer{}

	logger.WithContextFields(ctx).Infof("Connecting to DB (host=%s, maxConnections=%d)", dbHost, cfg.MaxConns)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		logger.WithContextFields(ctx).Errorf("Failed to create DB connection pool: %v\n", err)
		return nil, err
	}

	// NewWithConfig connects lazily; Ping to fail fast at startup like v4's ConnectConfig.
	if err := pool.Ping(ctx); err != nil {
		logger.WithContextFields(ctx).Errorf("Unable to connect to DB: %v\n", err)
		return nil, err
	}

	logger.WithContextFields(ctx).Infof("Successfully connected to DB %s", dbHost)

	// Auto migrate-up the DB if enabled.
	if dbAutoMigrateEnabled {
		logger.WithContextFields(ctx).Info("Starting DB migrate")

		migrations, err := newMigrations(logger, cfg.ConnString())
		if err != nil {
			return nil, err
		}

		err = migrations.migrateUp()
		if err == migrate.ErrNoChange {
			logger.WithContextFields(ctx).Info("No migration necessary since DB is already on latest version")
		} else if err != nil {
			logger.WithContextFields(ctx).Errorf("Unable to migrate DB: %v", err)
			return nil, err
		} else {
			logger.WithContextFields(ctx).Info("Successfully migrated DB to latest version")
		}
	}

	dbClient := &Client{
		conn:   pool,
		logger: logger,
	}

	dbClient.Announcements = NewAnnouncements(dbClient)
	dbClient.AsymSigningKeys = NewAsymSigningKeys(dbClient)
	dbClient.Events = NewEvents(dbClient)
	dbClient.Groups = NewGroups(dbClient)
	dbClient.Runs = NewRuns(dbClient)
	dbClient.Jobs = NewJobs(dbClient)
	dbClient.ConfigurationVersions = NewConfigurationVersions(dbClient)
	dbClient.StateVersionOutputs = NewStateVersionOutputs(dbClient)
	dbClient.LockedTerraformProviders = NewLockedTerraformProviders(dbClient)
	dbClient.Workspaces = NewWorkspaces(dbClient)
	dbClient.StateVersions = NewStateVersions(dbClient)
	dbClient.ManagedIdentities = NewManagedIdentities(dbClient)
	dbClient.ServiceAccounts = NewServiceAccounts(dbClient)
	dbClient.Users = NewUsers(dbClient)
	dbClient.NamespaceMemberships = NewNamespaceMemberships(dbClient)
	dbClient.Teams = NewTeams(dbClient)
	dbClient.TeamMembers = NewTeamMembers(dbClient)
	dbClient.Transactions = NewTransactions(dbClient)
	dbClient.Variables = NewVariables(dbClient)
	dbClient.VariableVersions = NewVariableVersions(dbClient)
	dbClient.TerraformProviders = NewTerraformProviders(dbClient)
	dbClient.TerraformProviderVersions = NewTerraformProviderVersions(dbClient)
	dbClient.TerraformProviderPlatforms = NewTerraformProviderPlatforms(dbClient)
	dbClient.TerraformProviderDocItems = NewTerraformProviderDocItems(dbClient)
	dbClient.TerraformModules = NewTerraformModules(dbClient)
	dbClient.TerraformModuleVersions = NewTerraformModuleVersions(dbClient)
	dbClient.TerraformModuleAttestations = NewTerraformModuleAttestations(dbClient)
	dbClient.Packages = NewPackages(dbClient)
	dbClient.PackageVersions = NewPackageVersions(dbClient)
	dbClient.Policies = NewPolicies(dbClient)
	dbClient.RunGates = NewRunGates(dbClient)
	dbClient.RunGateApprovals = NewRunGateApprovals(dbClient)
	dbClient.GPGKeys = NewGPGKeys(dbClient)
	dbClient.SCIMTokens = NewSCIMTokens(dbClient)
	dbClient.VCSProviders = NewVCSProviders(dbClient)
	dbClient.WorkspaceVCSProviderLinks = NewWorkspaceVCSProviderLinks(dbClient)
	dbClient.WorkspaceAssessments = NewWorkspaceAssessments(dbClient)
	dbClient.ActivityEvents = NewActivityEvents(dbClient)
	dbClient.AuditLogs = NewAuditLogs(dbClient)
	dbClient.AuditEventOutbox = NewAuditEventOutbox(dbClient)
	dbClient.AuditEvents = NewAuditEvents(dbClient)
	dbClient.Partitions = NewPartitions(dbClient)
	dbClient.AuditPIIKeys = NewAuditPIIKeys(dbClient)
	dbClient.IntermediateDataKeys = NewIntermediateDataKeys(dbClient)
	dbClient.VCSEvents = NewVCSEvents(dbClient)
	dbClient.Roles = NewRoles(dbClient)
	dbClient.Runners = NewRunners(dbClient)
	dbClient.ResourceLimits = NewResourceLimits(dbClient)
	dbClient.TerraformProviderVersionMirrors = NewTerraformProviderVersionMirrors(dbClient)
	dbClient.TerraformProviderPlatformMirrors = NewTerraformProviderPlatformMirrors(dbClient)
	dbClient.MaintenanceModes = NewMaintenanceModes(dbClient)
	dbClient.LogStreams = NewLogStreams(dbClient)
	dbClient.LogStreamChunks = NewLogStreamChunks(dbClient)
	dbClient.RunnerSessions = NewRunnerSessions(dbClient)
	dbClient.UserSessions = NewUserSessions(dbClient)
	dbClient.SchemaMigrations = NewSchemaMigrations(dbClient)
	dbClient.NotificationPreferences = NewNotificationPreferences(dbClient)
	dbClient.FederatedRegistries = NewFederatedRegistries(dbClient)
	dbClient.NamespaceFavorites = NewNamespaceFavorites(dbClient)
	dbClient.AgentSessions = NewAgentSessions(dbClient)
	dbClient.AgentSessionRuns = NewAgentSessionRuns(dbClient)
	dbClient.AgentSessionMessages = NewAgentSessionMessages(dbClient)
	dbClient.AgentCreditQuotas = NewAgentCreditQuotas(dbClient)
	dbClient.WorkItemsQueue = NewWorkItemsQueue(dbClient)
	dbClient.ObjectStoreRefs = NewObjectStoreRefs(dbClient)
	dbClient.CleanupPolicies = NewCleanupPolicies(dbClient)
	dbClient.WorkspaceRoleBindings = NewWorkspaceRoleBindings(dbClient)
	dbClient.Namespaces = NewNamespaces(dbClient)
	dbClient.EmailOutboxItems = NewEmailOutboxItems(dbClient)
	dbClient.EmailRecipients = NewEmailRecipients(dbClient)
	dbClient.EmailSuppressions = NewEmailSuppressions(dbClient)

	return dbClient, nil
}

// Close will close the database connections
func (db *Client) Close(_ context.Context) {
	db.conn.Close()
}

func (db *Client) getConnection(ctx context.Context) connection {
	trx, ok := ctx.Value(txKey).(pgx.Tx)
	if !ok {
		// Return a normal DB connection if no transaction exists
		return db.conn
	}
	// Return transaction if it exists on the context
	return trx
}

// requireTx fails a method that is only correct inside the caller's transaction, rather than letting its
// statements commit one at a time.
func requireTx(ctx context.Context) error {
	if _, ok := ctx.Value(txKey).(pgx.Tx); !ok {
		return te.New("must run in a transaction", te.WithErrorCode(te.EInternal))
	}
	return nil
}

// requireNoTx fails a method whose locks must be released when its statement ends, not held until a commit.
func requireNoTx(ctx context.Context) error {
	if _, ok := ctx.Value(txKey).(pgx.Tx); ok {
		return te.New("must not run in a transaction", te.WithErrorCode(te.EInternal))
	}
	return nil
}

// sqlGenerator is implemented by all goqu dataset types (Select/Insert/Update/Delete).
type sqlGenerator interface {
	ToSQL() (string, []interface{}, error)
}

// toSQLWithTag generates the SQL for a goqu query and prepends an operation comment used
// to tag the query for DB-side correlation and per-query Prometheus metrics. The
// tag must be a static, bounded literal (e.g. "jobs.getJob").
func toSQLWithTag(tag string, query sqlGenerator) (string, []interface{}, error) {
	sql, args, err := query.ToSQL()
	if err != nil {
		return "", nil, err
	}
	return sqltag.Inject(tag, sql), args, nil
}

// marshalOptionalJSON marshals a nilable pointer for a JSONB column, returning nil bytes (SQL NULL)
// for a nil pointer rather than the JSON literal "null". It wraps marshal failures with context.
func marshalOptionalJSON[T any](v *T) ([]byte, error) {
	if v == nil {
		return nil, nil
	}

	data, err := json.Marshal(v)
	if err != nil {
		return nil, te.Wrap(err, "failed to marshal column to JSON")
	}

	return data, nil
}

// RetryOnOLE will retry the given function if an optimistic lock error occurs
func (db *Client) RetryOnOLE(ctx context.Context, fn func() error, options ...RetryOnOLEOption) error {
	opts := &retryOnOLEOptions{
		attempts: 1000,
		delay:    10 * time.Millisecond,
	}

	for _, o := range options {
		o(opts)
	}

	return retry.Do(
		func() error {
			err := fn()
			if te.ErrorCode(err) == te.EOptimisticLock {
				optimisticLockErrors.Inc()
			}
			return err
		},
		retry.Attempts(opts.attempts),
		retry.DelayType(retry.FixedDelay),
		retry.Delay(opts.delay),
		retry.RetryIf(func(err error) bool {
			// Only retry on optimistic lock errors
			return te.ErrorCode(err) == te.EOptimisticLock
		}),
		retry.OnRetry(func(n uint, _ error) {
			// Explicitly do nothing
			if n > 100 {
				db.logger.WithContextFields(ctx).Errorf("Warning, OLE retry function has reached %d attempts", n)
			}
		}),
		retry.LastErrorOnly(true),
		retry.Context(ctx),
	)
}

// textArrayLiteral encodes values as a Postgres text array literal, e.g. {a,"b c"}. goqu expands a slice argument
// into a list of placeholders, so passing the literal as one string (cast in SQL, e.g. ?::text::uuid[]) keeps the
// whole array in a single parameter.
func textArrayLiteral(values []string) (string, error) {
	buf, err := pgtype.NewMap().Encode(pgtype.TextArrayOID, pgtype.TextFormatCode, values, nil)
	if err != nil {
		return "", err
	}
	return string(buf), nil
}

// qualifiedFields prefixes each field with its table name, e.g. for selecting from a join.
func qualifiedFields(table string, fields []interface{}) []interface{} {
	qualified := make([]interface{}, len(fields))
	for i, field := range fields {
		qualified[i] = fmt.Sprintf("%s.%s", table, field)
	}
	return qualified
}

type scanner interface {
	Scan(dest ...interface{}) error
}

func isUniqueViolation(pgErr *pgconn.PgError) bool {
	return pgErr.Code == pgerrcode.UniqueViolation
}

func isForeignKeyViolation(pgErr *pgconn.PgError) bool {
	return pgErr.Code == pgerrcode.ForeignKeyViolation
}

func isInvalidIDViolation(pgErr *pgconn.PgError) bool {
	return pgErr.Code == pgerrcode.InvalidTextRepresentation && pgErr.Routine == "string_to_uuid"
}

func asPgError(err error) *pgconn.PgError {
	var pgErr *pgconn.PgError
	ok := errors.As(err, &pgErr)
	if ok {
		return pgErr
	}
	return nil
}

func newResourceID() string {
	return uuid.Must(uuid.NewV7()).String()
}

func nullableString(val string) sql.NullString {
	return sql.NullString{
		String: val,
		Valid:  val != "",
	}
}

// Produce a rounded version of current time suitable for storing in the DB.
// Because time.Now().UTC() returns nanosecond precision but the DB stores only
// microseconds, it is necessary to round the time to the nearest microsecond
// before storing it.
func currentTime() time.Time {
	return time.Now().UTC().Round(time.Microsecond)
}

// escapeLikePattern escapes the LIKE metacharacters in s so it can be used as a
// literal prefix in a LIKE pattern. Namespace path segments may contain '_'
// (a LIKE single-char wildcard), so an unescaped prefix like "team_a/%" would
// also match sibling trees such as "teamXa/...". PostgreSQL's LIKE treats '\' as
// the default escape character, so escaping '\', '%' and '_' makes the prefix
// match literally. The trailing "/%" the caller appends is intentionally left as
// a wildcard.
func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}
