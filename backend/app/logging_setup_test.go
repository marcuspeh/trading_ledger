package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/marcuspeh/trade_recorder/backend/app/config"
)

func TestSetupLoggingInstallsStdoutLogger(t *testing.T) {
	var buf bytes.Buffer
	logger := setupLoggingTo(config.Settings{LogLevel: "INFO"}, &buf)
	logger.Info("hello", "k", "v")

	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line); err != nil {
		t.Fatalf("decode log line %q: %v", buf.String(), err)
	}
	if line["msg"] != "hello" || line["k"] != "v" {
		t.Fatalf("unexpected log line: %v", line)
	}
}

func TestSetupLoggingRespectsLogLevel(t *testing.T) {
	var buf bytes.Buffer
	logger := setupLoggingTo(config.Settings{LogLevel: "WARN"}, &buf)
	logger.Info("suppressed")
	logger.Warn("shown")
	out := buf.String()
	if strings.Contains(out, "suppressed") {
		t.Fatalf("INFO log emitted at WARN level: %s", out)
	}
	if !strings.Contains(out, "shown") {
		t.Fatalf("WARN log missing: %s", out)
	}
}

func TestParseSlogLevel(t *testing.T) {
	cases := map[string]slog.Level{
		"DEBUG":   slog.LevelDebug,
		"INFO":    slog.LevelInfo,
		"WARN":    slog.LevelWarn,
		"WARNING": slog.LevelWarn,
		"ERROR":   slog.LevelError,
		"":        slog.LevelInfo,
	}
	for in, want := range cases {
		if got := parseSlogLevel(in); got != want {
			t.Errorf("parseSlogLevel(%q) = %v, want %v", in, got, want)
		}
	}
}
