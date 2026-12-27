package tests

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/marcuspeh/trade_recorder/backend/app/api"
	"github.com/marcuspeh/trade_recorder/backend/app/config"
	"github.com/marcuspeh/trade_recorder/backend/app/database"
	"github.com/marcuspeh/trade_recorder/backend/app/services"
)

// Integration tests run against a real MySQL 8 database. They read
// TEST_MYSQL_DSN (documented in README) or fall back to the compose test
// service defined in backend/docker-compose.test.yml on 127.0.0.1:3307. When
// no test database is reachable every integration test skips cleanly so plain
// `go test ./...` / `make test` still passes on machines without MySQL/Docker.
const (
	testMySQLDSNEnv      = "TEST_MYSQL_DSN"
	defaultTestMySQLDSN  = "trade_tracker:trade_tracker_password@tcp(127.0.0.1:3307)/trade_tracker_test?parseTime=true&loc=UTC&charset=utf8mb4&time_zone=%27%2B00%3A00%27"
	testDBUnavailableMsg = "integration: MySQL test database not reachable; start backend/docker-compose.test.yml or set TEST_MYSQL_DSN"
	probeTimeout         = 2 * time.Second
)

// testDataTables are the ledger tables truncated between tests.
// schema_migrations is deliberately kept so migrations stay applied.
var testDataTables = []string{
	"fills",
	"orders",
	"positions",
	"account_snapshots",
}

func testMySQLSettings(t *testing.T) config.Settings {
	t.Helper()
	dsn := os.Getenv(testMySQLDSNEnv)
	if dsn == "" {
		dsn = defaultTestMySQLDSN
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("%s: parse DSN: %v", testMySQLDSNEnv, err)
	}
	if cfg.DBName == "" {
		t.Fatalf("%s: DSN must include a test database name", testMySQLDSNEnv)
	}
	if cfg.Net != "tcp" {
		t.Fatalf("%s: only tcp DSNs are supported (got net %q)", testMySQLDSNEnv, cfg.Net)
	}
	host, portStr, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		t.Fatalf("%s: parse address %q: %v", testMySQLDSNEnv, cfg.Addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		t.Fatalf("%s: invalid port in address %q", testMySQLDSNEnv, cfg.Addr)
	}
	return config.Settings{
		MySQLHost:     host,
		MySQLPort:     port,
		MySQLUser:     cfg.User,
		MySQLPassword: cfg.Passwd,
		MySQLDatabase: cfg.DBName,
	}
}

func probeOrSkip(t *testing.T, settings config.Settings) {
	t.Helper()
	db, err := sql.Open("mysql", settings.DSN())
	if err != nil {
		t.Skipf("%s (%v)", testDBUnavailableMsg, err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Skipf("%s (%s:%d/%s: %v)", testDBUnavailableMsg,
			settings.MySQLHost, settings.MySQLPort, settings.MySQLDatabase, err)
	}
}

func openMySQLTestDB(t *testing.T) (config.Settings, *sql.DB) {
	t.Helper()
	settings := testMySQLSettings(t)
	probeOrSkip(t, settings)
	ctx := context.Background()
	db, err := database.Open(ctx, settings)
	if err != nil {
		t.Fatalf("open migrated test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	if err := truncateAllTables(ctx, db); err != nil {
		t.Fatalf("reset test database: %v", err)
	}
	return settings, db
}

func truncateAllTables(ctx context.Context, db *sql.DB) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
		return fmt.Errorf("disable foreign key checks: %w", err)
	}
	for _, table := range testDataTables {
		if _, err := conn.ExecContext(ctx, "TRUNCATE TABLE `"+table+"`"); err != nil {
			_, _ = conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 1")
			return fmt.Errorf("truncate %s: %w", table, err)
		}
	}
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS = 1"); err != nil {
		return fmt.Errorf("re-enable foreign key checks: %w", err)
	}
	return nil
}

// --- full-stack HTTP environment over MySQL ---

type mysqlEnv struct {
	t        *testing.T
	settings config.Settings
	db       *sql.DB
	server   *httptest.Server
	client   *http.Client
}

// newMySQLEnv builds the production stack against the migrated test database.
func newMySQLEnv(t *testing.T) *mysqlEnv {
	t.Helper()
	settings, db := openMySQLTestDB(t)
	ledgerBook := services.NewLedgerBookService(services.NewSQLLedgerBookStore(db), services.LedgerBookConfig{
		Now:    func() time.Time { return tNow },
		Logger: discardLogger(),
	})
	router := api.NewRouter(api.Deps{
		Service: ledgerBook,
		DB:      db,
		Logger:  discardLogger(),
	})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &mysqlEnv{
		t:        t,
		settings: settings,
		db:       db,
		server:   server,
		client:   server.Client(),
	}
}

func (e *mysqlEnv) request(method, path string, body any, opts ...reqOption) (*http.Response, error) {
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rdr = strings.NewReader(b)
	case []byte:
		rdr = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, rdr)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, opt := range opts {
		opt(req)
	}
	return e.client.Do(req)
}

func (e *mysqlEnv) do(method, path string, body any, opts ...reqOption) *httptest.ResponseRecorder {
	e.t.Helper()
	resp, err := e.request(method, path, body, opts...)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		e.t.Fatalf("read response body: %v", err)
	}
	rec := httptest.NewRecorder()
	rec.Code = resp.StatusCode
	for k, vals := range resp.Header {
		for _, v := range vals {
			rec.Header().Add(k, v)
		}
	}
	rec.Body.Write(raw)
	return rec
}
