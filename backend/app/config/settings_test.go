package config

import (
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) string {
	return func(key string) string { return m[key] }
}

func TestLoadDefaults(t *testing.T) {
	got, err := LoadFrom(envMap(nil))
	if err != nil {
		t.Fatalf("LoadFrom returned error: %v", err)
	}
	want := Settings{
		Port:          8000,
		MySQLHost:     "localhost",
		MySQLPort:     3306,
		MySQLUser:     "trade_tracker",
		MySQLPassword: "trade_tracker_password",
		MySQLDatabase: "trade_tracker",
		LogLevel:      "INFO",
	}
	if got != want {
		t.Errorf("defaults mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	env := map[string]string{
		"TRADE_TRACKER_PORT": "9001",
		"MYSQL_HOST":         "mysql",
		"MYSQL_PORT":         "3307",
		"MYSQL_USER":         "custom_user",
		"MYSQL_PASSWORD":     "p@ss:w/ord",
		"MYSQL_DATABASE":     "custom_db",
		"LOG_LEVEL":          "debug",
	}
	got, err := LoadFrom(envMap(env))
	if err != nil {
		t.Fatalf("LoadFrom returned error: %v", err)
	}
	want := Settings{
		Port:          9001,
		MySQLHost:     "mysql",
		MySQLPort:     3307,
		MySQLUser:     "custom_user",
		MySQLPassword: "p@ss:w/ord",
		MySQLDatabase: "custom_db",
		LogLevel:      "DEBUG",
	}
	if got != want {
		t.Errorf("overrides mismatch:\n got: %+v\nwant: %+v", got, want)
	}
}

func TestLoadWarningNormalised(t *testing.T) {
	got, err := LoadFrom(envMap(map[string]string{"LOG_LEVEL": "WARNING"}))
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if got.LogLevel != "WARN" {
		t.Errorf("LogLevel = %q, want WARN", got.LogLevel)
	}
}

func TestLoadInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"bad port", map[string]string{"TRADE_TRACKER_PORT": "abc"}, "TRADE_TRACKER_PORT"},
		{"port range", map[string]string{"MYSQL_PORT": "70000"}, "MYSQL_PORT"},
		{"bad log level", map[string]string{"LOG_LEVEL": "verbose"}, "LOG_LEVEL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := LoadFrom(envMap(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %s", err, tc.want)
			}
		})
	}
}

func TestDSN(t *testing.T) {
	s := Settings{
		MySQLHost:     "mysql",
		MySQLPort:     3306,
		MySQLUser:     "trade_tracker",
		MySQLPassword: "p@ss:w/ord",
		MySQLDatabase: "trade_tracker",
	}
	dsn := s.DSN()
	for _, want := range []string{"p@ss:w/ord@tcp(mysql:3306)/trade_tracker", "parseTime=true", "loc=UTC", "charset=utf8mb4", "time_zone=%27%2B00%3A00%27"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("DSN %q does not contain %q", dsn, want)
		}
	}
}
