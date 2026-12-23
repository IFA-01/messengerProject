// Package testlog lets tests inspect what the code under test logged.
package testlog

import (
	"bytes"
	"log/slog"
	"os"
	"testing"
)

// Capture redirects the default slog logger to a buffer for the duration of
// the test and returns that buffer. Entries are JSON, one per line. Tests
// that use it must not run in parallel, because the default logger is global.
func Capture(t testing.TB) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	})
	return &logs
}
