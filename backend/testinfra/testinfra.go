package testinfra

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/amacneil/dbmate/v2/pkg/dbmate"
	_ "github.com/amacneil/dbmate/v2/pkg/driver/clickhouse" // blank import: triggers init() to register clickhouse driver with dbmate
	_ "github.com/amacneil/dbmate/v2/pkg/driver/postgres"   // blank import: triggers init() to register postgres driver with dbmate
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	chmodule "github.com/testcontainers/testcontainers-go/modules/clickhouse" // aliased to avoid conflict with clickhouse-go/v2
	pgmodule "github.com/testcontainers/testcontainers-go/modules/postgres"   // aliased for consistency with chmodule
	vkmodule "github.com/testcontainers/testcontainers-go/modules/valkey"
	"github.com/valkey-io/valkey-go"
)

const (
	// Test database credentials.
	postgresImage   = "postgres:16.3-alpine"
	clickhouseImage = "clickhouse/clickhouse-server:26.8.36.3-alpine"
	valkeyImage     = "valkey/valkey:9.0.0-alpine"
	testDBUser      = "test"
	testDBPassword  = "test"
	testDBName      = "measure"

	// ClickHouse test users created by init-clickhouse.sh.
	testCHAdminUser    = "test_admin"
	testCHOperatorUser = "test_operator"
	testCHReaderUser   = "test_reader"
	testCHAgentSQLUser = "test_agent_sql"
)

// repoRoot returns the absolute path to the repository root.
// This file lives at backend/testinfra/testinfra.go, so the
// repo root is two directories up.
func repoRoot() string {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		log.Fatal("unable to determine repo root via runtime.Caller")
	}
	return filepath.Join(filepath.Dir(filename), "..", "..")
}

// terminate stops a test container without waiting for a grace period. Its
// data is discarded, and some servers take until Docker's stop timeout to
// shut down gracefully.
func terminate(container testcontainers.Container) {
	container.Terminate(context.Background(), testcontainers.StopTimeout(0))
}

// runMigrations runs all dbmate migrations from the given directory
// against the database at the given URL.
func runMigrations(rawURL string, migDir string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		log.Fatalf("failed to parse migration URL: %v", err)
	}

	db := dbmate.New(u)
	db.AutoDumpSchema = false
	db.MigrationsDir = []string{migDir}

	if err := db.Migrate(); err != nil {
		log.Fatalf("failed to run migrations from %s: %v", migDir, err)
	}
}

// SetupPostgres starts a Postgres container, creates the measure schema,
// runs all migrations from self-host/postgres/, and returns a *pgxpool.Pool
// plus a cleanup function.
func SetupPostgres(ctx context.Context) (*pgxpool.Pool, func()) {
	container, err := pgmodule.Run(ctx,
		postgresImage,
		pgmodule.WithDatabase(testDBName),
		pgmodule.WithUsername(testDBUser),
		pgmodule.WithPassword(testDBPassword),
		pgmodule.WithSQLDriver("pgx"),
		pgmodule.BasicWaitStrategies(),
	)
	if err != nil {
		log.Fatalf("failed to start postgres container: %v", err)
	}

	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		log.Fatalf("failed to get postgres connection string: %v", err)
	}

	poolConfig, err := pgxpool.ParseConfig(connStr)
	if err != nil {
		log.Fatalf("failed to parse postgres config: %v", err)
	}
	poolConfig.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	poolConfig.ConnConfig.RuntimeParams["search_path"] = "measure"

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		log.Fatalf("failed to create postgres pool: %v", err)
	}

	// Create the measure schema used by all tables.
	if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS measure"); err != nil {
		log.Fatalf("failed to create measure schema: %v", err)
	}

	// Run all Postgres migrations using dbmate.
	// search_path includes both dbmate (for schema_migrations) and measure.
	migDir := filepath.Join(repoRoot(), "self-host", "postgres")
	pgURL, err := url.Parse(connStr)
	if err != nil {
		log.Fatalf("failed to parse postgres URL for migrations: %v", err)
	}
	q := pgURL.Query()
	q.Set("search_path", "dbmate,measure")
	q.Set("sslmode", "disable")
	pgURL.RawQuery = q.Encode()
	runMigrations(pgURL.String(), migDir)

	cleanup := func() {
		pool.Close()
		terminate(container)
	}

	return pool, cleanup
}

// ClickHouseConns holds connections for the ClickHouse users under test.
type ClickHouseConns struct {
	// Admin bypasses row policies and is used for seeding and cleanup.
	Admin driver.Conn
	// Reader is restricted by the team_isolation row policy.
	Reader driver.Conn
	// AgentSQL is restricted by the agent_team_isolation row policy.
	AgentSQL driver.Conn
}

// SetupClickHouse starts a ClickHouse container, creates users, roles, and
// row policies with init-clickhouse.sh, runs migrations from
// self-host/clickhouse/, and returns the connections and cleanup function.
func SetupClickHouse(ctx context.Context) (ClickHouseConns, func()) {
	chDir := filepath.Join(repoRoot(), "self-host", "clickhouse")

	container, err := chmodule.Run(ctx,
		clickhouseImage,
		chmodule.WithDatabase(testDBName),
		chmodule.WithUsername(testDBUser),
		chmodule.WithPassword(testDBPassword),
		chmodule.WithConfigFile(filepath.Join(chDir, "config", "config.xml")),
		chmodule.WithInitScripts(filepath.Join(chDir, "init-clickhouse.sh")),
		testcontainers.WithEnv(map[string]string{
			"CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT": "1",
			"CLICKHOUSE_ADMIN_USER":                testCHAdminUser,
			"CLICKHOUSE_ADMIN_PASSWORD":            testDBPassword,
			"CLICKHOUSE_OPERATOR_USER":             testCHOperatorUser,
			"CLICKHOUSE_OPERATOR_PASSWORD":         testDBPassword,
			"CLICKHOUSE_READER_USER":               testCHReaderUser,
			"CLICKHOUSE_READER_PASSWORD":           testDBPassword,
			"CLICKHOUSE_AGENT_SQL_USER":            testCHAgentSQLUser,
			"CLICKHOUSE_AGENT_SQL_PASSWORD":        testDBPassword,
		}),
	)
	if err != nil {
		log.Fatalf("failed to start clickhouse container: %v", err)
	}

	connStr, err := container.ConnectionString(ctx)
	if err != nil {
		log.Fatalf("failed to get clickhouse connection string: %v", err)
	}

	// Run all ClickHouse migrations using dbmate. With async_insert=1, each
	// insert into schema_migrations waits for a buffer flush. Disable it on
	// the migration connection.
	migURL, err := url.Parse(connStr)
	if err != nil {
		log.Fatalf("failed to parse clickhouse URL for migrations: %v", err)
	}
	q := migURL.Query()
	q.Set("async_insert", "0")
	migURL.RawQuery = q.Encode()
	runMigrations(migURL.String(), chDir)

	conns := ClickHouseConns{
		Admin:    openClickHouse(ctx, connStr, testDBUser),
		Reader:   openClickHouse(ctx, connStr, testCHReaderUser),
		AgentSQL: openClickHouse(ctx, connStr, testCHAgentSQLUser),
	}

	cleanup := func() {
		conns.Admin.Close()
		conns.Reader.Close()
		conns.AgentSQL.Close()
		terminate(container)
	}

	return conns, cleanup
}

// openClickHouse connects to the ClickHouse server at connStr as user.
func openClickHouse(ctx context.Context, connStr, user string) driver.Conn {
	opts, err := clickhouse.ParseDSN(connStr)
	if err != nil {
		log.Fatalf("failed to parse clickhouse DSN: %v", err)
	}
	opts.Auth.Username = user

	conn, err := clickhouse.Open(opts)
	if err != nil {
		log.Fatalf("failed to open clickhouse connection as %s: %v", user, err)
	}

	if err := conn.Ping(ctx); err != nil {
		log.Fatalf("failed to ping clickhouse as %s: %v", user, err)
	}

	return conn
}

// SetupValkey starts a Valkey container and returns a valkey.Client
// plus a cleanup function.
func SetupValkey(ctx context.Context) (valkey.Client, func()) {
	container, err := vkmodule.Run(ctx, valkeyImage)
	if err != nil {
		log.Fatalf("failed to start valkey container: %v", err)
	}

	connStr, err := container.ConnectionString(ctx)
	if err != nil {
		log.Fatalf("failed to get valkey connection string: %v", err)
	}

	// ConnectionString returns a URI like "redis://host:port".
	// valkey-go expects "host:port".
	u, err := url.Parse(connStr)
	if err != nil {
		log.Fatalf("failed to parse valkey connection string: %v", err)
	}
	addr := fmt.Sprintf("%s:%s", u.Hostname(), u.Port())

	client, err := valkey.NewClient(valkey.ClientOption{
		InitAddress: []string{addr},
	})
	if err != nil {
		log.Fatalf("failed to create valkey client: %v", err)
	}

	cleanup := func() {
		client.Close()
		terminate(container)
	}

	return client, cleanup
}

// Services selects the containers for Start to run.
type Services struct {
	Postgres   bool
	ClickHouse bool
	Valkey     bool
	Minio      bool
}

// Stack holds the clients for the containers started by Start. Clients are
// nil, and MinioEndpoint is empty, for services that were not selected.
type Stack struct {
	PgPool        *pgxpool.Pool
	ChConn        driver.Conn
	VK            valkey.Client
	MinioEndpoint string

	cleanups []func()
}

// Start runs the selected containers concurrently.
func Start(ctx context.Context, services Services) *Stack {
	stack := &Stack{}
	var mu sync.Mutex
	addCleanup := func(cleanup func()) {
		mu.Lock()
		defer mu.Unlock()
		stack.cleanups = append(stack.cleanups, cleanup)
	}

	var wg sync.WaitGroup
	if services.Postgres {
		wg.Go(func() {
			pool, cleanup := SetupPostgres(ctx)
			stack.PgPool = pool
			addCleanup(cleanup)
		})
	}
	if services.ClickHouse {
		wg.Go(func() {
			conns, cleanup := SetupClickHouse(ctx)
			stack.ChConn = conns.Admin
			addCleanup(cleanup)
		})
	}
	if services.Valkey {
		wg.Go(func() {
			client, cleanup := SetupValkey(ctx)
			stack.VK = client
			addCleanup(cleanup)
		})
	}
	if services.Minio {
		wg.Go(func() {
			endpoint, cleanup := SetupMinio(ctx)
			stack.MinioEndpoint = endpoint
			addCleanup(cleanup)
		})
	}
	wg.Wait()

	return stack
}

// Cleanup closes the clients and terminates the stack's containers
// concurrently.
func (s *Stack) Cleanup() {
	var wg sync.WaitGroup
	for _, cleanup := range s.cleanups {
		wg.Go(cleanup)
	}
	wg.Wait()
}
