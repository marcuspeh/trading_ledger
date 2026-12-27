// Package config loads environment-based service settings.
//
// Every setting has a default so the service can boot for local development
// without an .env file; an empty or unset environment variable falls back to
// the default. Malformed values are rejected with an error naming the
// offending variable.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

const (
	defaultPort          = 8000
	defaultMySQLHost     = "localhost"
	defaultMySQLPort     = 3306
	defaultMySQLUser     = "trade_tracker"
	defaultMySQLPassword = "trade_tracker_password"
	defaultMySQLDatabase = "trade_tracker"
	defaultLogLevel      = "INFO"
)

// Settings holds all runtime configuration for the service.
type Settings struct {
	// Port is the HTTP listen port (TRADE_TRACKER_PORT).
	Port int

	// MySQL connection settings (MYSQL_HOST, MYSQL_PORT, MYSQL_USER,
	// MYSQL_PASSWORD, MYSQL_DATABASE).
	MySQLHost     string
	MySQLPort     int
	MySQLUser     string
	MySQLPassword string
	MySQLDatabase string

	// LogLevel is uppercase and one of DEBUG, INFO, WARN, ERROR ("WARNING"
	// is normalised to "WARN") (LOG_LEVEL).
	LogLevel string
}

// Load reads settings from the process environment.
func Load() (Settings, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads settings using getenv, which must behave like os.Getenv.
func LoadFrom(getenv func(string) string) (Settings, error) {
	var errs []error
	collect := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}

	port, err := parsePort("TRADE_TRACKER_PORT", getenv("TRADE_TRACKER_PORT"), defaultPort)
	collect(err)

	mysqlPort, err := parsePort("MYSQL_PORT", getenv("MYSQL_PORT"), defaultMySQLPort)
	collect(err)

	mysqlHost := envOr(getenv, "MYSQL_HOST", defaultMySQLHost)
	if strings.TrimSpace(mysqlHost) == "" {
		collect(fmt.Errorf("MYSQL_HOST: must not be empty"))
	}
	mysqlUser := envOr(getenv, "MYSQL_USER", defaultMySQLUser)
	if strings.TrimSpace(mysqlUser) == "" {
		collect(fmt.Errorf("MYSQL_USER: must not be empty"))
	}
	mysqlDatabase := envOr(getenv, "MYSQL_DATABASE", defaultMySQLDatabase)
	if strings.TrimSpace(mysqlDatabase) == "" {
		collect(fmt.Errorf("MYSQL_DATABASE: must not be empty"))
	}
	mysqlPassword := envOr(getenv, "MYSQL_PASSWORD", defaultMySQLPassword)

	logLevel, err := parseLogLevel("LOG_LEVEL", getenv("LOG_LEVEL"), defaultLogLevel)
	collect(err)

	if len(errs) > 0 {
		return Settings{}, errors.Join(errs...)
	}

	return Settings{
		Port:          port,
		MySQLHost:     mysqlHost,
		MySQLPort:     mysqlPort,
		MySQLUser:     mysqlUser,
		MySQLPassword: mysqlPassword,
		MySQLDatabase: mysqlDatabase,
		LogLevel:      logLevel,
	}, nil
}

// DSN returns the go-sql-driver/mysql DSN for the configured MySQL server.
//
// The driver parses the password as everything between the first ':' and the
// last '@' before the '/', so '@', ':' and '/' in credentials are safe.
//
// time_zone is pinned to '+00:00' (URL-encoded) so server-side defaults such
// as DEFAULT CURRENT_TIMESTAMP(3) write UTC. The numeric offset is used
// instead of the named 'UTC' zone so no MySQL time zone tables are required.
func (s Settings) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&loc=UTC&charset=utf8mb4&time_zone=%%27%%2B00%%3A00%%27",
		s.MySQLUser, s.MySQLPassword, s.MySQLHost, s.MySQLPort, s.MySQLDatabase)
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}

func parsePort(name, raw string, def int) (int, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return def, nil
	}
	p, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid port %q", name, raw)
	}
	if p < 1 || p > 65535 {
		return 0, fmt.Errorf("%s: port %d out of range 1-65535", name, p)
	}
	return p, nil
}

func parseLogLevel(name, raw, def string) (string, error) {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if v == "" {
		return def, nil
	}
	switch v {
	case "DEBUG", "INFO", "WARN", "ERROR":
		return v, nil
	case "WARNING":
		return "WARN", nil
	default:
		return "", fmt.Errorf("%s: invalid log level %q (want DEBUG, INFO, WARN, ERROR)", name, raw)
	}
}
