package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testJWTSecret = "0123456789abcdef0123456789abcdef"

// setRunEnv configures run() through the environment, the same way it is configured in production.
func setRunEnv(t *testing.T, databaseURL, port string) {
	t.Helper()
	t.Setenv("DATABASE_URL", databaseURL)
	t.Setenv("JWT_SECRET", testJWTSecret)
	t.Setenv("SERVER_PORT", port)
}

// testDatabaseURL skips the test unless TEST_DATABASE_URL points at a
// PostgreSQL database with the migrations applied.
func testDatabaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	return url
}

func freePort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	defer listener.Close()
	return strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
}

func waitUntilServing(t *testing.T, port string) {
	t.Helper()
	for range 50 {
		resp, err := http.Get("http://127.0.0.1:" + port + "/ping")
		if err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("server did not start")
}

func TestRunFailsWhenDatabaseIsUnreachable(t *testing.T) {
	// Nothing listens on port 1, so the connection is refused.
	setRunEnv(t, "postgres://user:pass@127.0.0.1:1/missing?sslmode=disable", freePort(t))

	err := run(context.Background())

	if err == nil || !strings.Contains(err.Error(), "connect to DB") {
		t.Fatalf("got %v, want a connect to DB error", err)
	}
}

func TestRunFailsWhenPortIsBusy(t *testing.T) {
	occupied, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatalf("occupy a port: %v", err)
	}
	defer occupied.Close()
	port := strconv.Itoa(occupied.Addr().(*net.TCPAddr).Port)
	setRunEnv(t, testDatabaseURL(t), port)

	done := make(chan error, 1)
	go func() { done <- run(context.Background()) }()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "listen") {
			t.Fatalf("got %v, want a listen error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("run did not return on a busy port")
	}
}

func TestRunFinishesInFlightRequestOnShutdown(t *testing.T) {
	port := freePort(t)
	setRunEnv(t, testDatabaseURL(t), port)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	waitUntilServing(t, port)

	// Send a login request but hold back part of its body, so it is still
	// in flight when shutdown begins.
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close()
	body := `{"email":"nobody@example.com","password":"irrelevant"}`
	sent := len(body) / 2
	fmt.Fprintf(conn, "POST /v1/login HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body[:sent])
	time.Sleep(200 * time.Millisecond)

	cancel() // what Ctrl+C or SIGTERM does in main
	time.Sleep(500 * time.Millisecond)

	select {
	case err := <-done:
		t.Fatalf("run returned (%v) while a request was still in flight", err)
	default:
	}
	if extra, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second); err == nil {
		extra.Close()
		t.Error("server still accepts new connections during shutdown")
	}

	// The held request must still be served, database query included.
	fmt.Fprint(conn, body[sent:])
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	statusLine, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("in-flight request got no response: %v", err)
	}
	if !strings.Contains(statusLine, "401") {
		t.Errorf("in-flight request got %q, want 401", strings.TrimSpace(statusLine))
	}

	select {
	case err := <-done:
		if err != nil {
			t.Errorf("run returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after the last request finished")
	}
}
