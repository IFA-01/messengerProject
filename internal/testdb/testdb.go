// Package testdb has helpers for integration tests that need a real PostgreSQL.
//
// Such tests are skipped unless TEST_DATABASE_URL points at a database with
// the migrations applied. Use a dedicated database, never the development one.
package testdb

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const urlEnv = "TEST_DATABASE_URL"

var nameSeq atomic.Int64

// URL returns the test database URL, or skips the test when it is not set.
func URL(t testing.TB) string {
	t.Helper()
	url := os.Getenv(urlEnv)
	if url == "" {
		t.Skip(urlEnv + " is not set")
	}
	return url
}

// Open connects to the test database, or skips the test when it is not
// configured. The pool is closed when the test ends.
func Open(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), URL(t))
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	return pool
}

// UniqueName keeps test data from colliding across tests and repeated runs.
func UniqueName(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixNano(), nameSeq.Add(1))
}

// User is a row created by CreateUser.
type User struct {
	ID       int64
	Username string
	Email    string
}

// CreateUser inserts a user with a unique name and removes it, with every
// chat it belongs to, when the test ends. The stored password hash is a
// placeholder, so the user cannot log in.
func CreateUser(t testing.TB, pool *pgxpool.Pool, prefix string) User {
	t.Helper()
	user := User{Username: UniqueName(prefix)}
	user.Email = user.Username + "@example.com"
	err := pool.QueryRow(context.Background(),
		`INSERT INTO users (username, nickname, email, password_hash)
		 VALUES ($1, $1, $2, 'not-a-real-hash') RETURNING id`,
		user.Username, user.Email,
	).Scan(&user.ID)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	DeleteUserOnCleanup(t, pool, user.Username)
	return user
}

// DeleteUserOnCleanup removes the user and every chat they belong to when the
// test ends. It is safe to call for a username that was never created.
func DeleteUserOnCleanup(t testing.TB, pool *pgxpool.Pool, username string) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		_, err := pool.Exec(ctx, `
			DELETE FROM chats WHERE id IN (
				SELECT cm.chat_id FROM chat_members cm
				JOIN users u ON u.id = cm.user_id
				WHERE u.username = $1
			)`, username)
		if err != nil {
			t.Errorf("cleanup chats of %s: %v", username, err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM users WHERE username = $1`, username); err != nil {
			t.Errorf("cleanup user %s: %v", username, err)
		}
	})
}

// Count runs a query that returns a single integer, such as SELECT count(*).
func Count(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// ChatCount returns how many chats the user is a member of.
func ChatCount(t testing.TB, pool *pgxpool.Pool, userID int64) int {
	t.Helper()
	return Count(t, pool, `SELECT count(*) FROM chat_members WHERE user_id = $1`, userID)
}
