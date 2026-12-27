// Logging setup for the ledger service: structured JSON on stdout via
// log/slog, with no external log shipping.
package main

import (
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/marcuspeh/trade_recorder/backend/app/config"
)

// setupLogging configures the process default slog logger.
func setupLogging(settings config.Settings) *slog.Logger {
	return setupLoggingTo(settings, os.Stdout)
}

func setupLoggingTo(settings config.Settings, out io.Writer) *slog.Logger {
	level := parseSlogLevel(settings.LogLevel)
	logger := slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)
	return logger
}

func parseSlogLevel(name string) slog.Level {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "DEBUG":
		return slog.LevelDebug
	case "WARN", "WARNING":
		return slog.LevelWarn
	case "ERROR":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
