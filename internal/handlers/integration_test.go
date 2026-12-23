package handlers

// Integration tests run against a real PostgreSQL. They are skipped unless
// TEST_DATABASE_URL points at a database with the migrations applied.
// Use a dedicated database: the tests create and delete their own users and chats.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/IFA-01/messenger/internal/repository/queries"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const foreignKeyViolation = "23503"

var testNameSeq atomic.Int64

func integrationDB(t *testing.T) (*pgxpool.Pool, *queries.Queries) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	return pool, queries.New(pool)
}

// uniqueName keeps test data from colliding across tests and repeated runs.
func uniqueName(prefix string) string {
	return fmt.Sprintf("%s_%d_%d", prefix, time.Now().UnixNano(), testNameSeq.Add(1))
}

// deleteUserOnCleanup removes the user and every chat they belong to when the test ends.
func deleteUserOnCleanup(t *testing.T, pool *pgxpool.Pool, username string) {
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

func createTestUser(t *testing.T, pool *pgxpool.Pool, q *queries.Queries, prefix string) queries.User {
	t.Helper()
	name := uniqueName(prefix)
	user, err := q.CreateUser(context.Background(), queries.CreateUserParams{
		Username:     name,
		Nickname:     name,
		Email:        name + "@example.com",
		PasswordHash: "not-a-real-hash",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	deleteUserOnCleanup(t, pool, name)
	return user
}

func countRows(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func chatCount(t *testing.T, pool *pgxpool.Pool, user queries.User) int {
	t.Helper()
	return countRows(t, pool, `SELECT count(*) FROM chat_members WHERE user_id = $1`, user.ID)
}

func decodeJSON(rec *httptest.ResponseRecorder, v any) error {
	return json.Unmarshal(rec.Body.Bytes(), v)
}

func postJSON(handler http.Handler, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return rec
}

// requestChat calls the create-chat handler as `from` and returns the status and chat ID.
// It reports nothing itself, so it is safe to call from goroutines.
func requestChat(pool *pgxpool.Pool, q *queries.Queries, from, to queries.User) (int, int64) {
	body := fmt.Sprintf(`{"username": %q, "name": %q}`, to.Username, from.Username+"-"+to.Username)
	req := withUserID(httptest.NewRequest(http.MethodPost, "/v1/chats", strings.NewReader(body)), from.ID)
	rec := httptest.NewRecorder()
	HandleCreateChat(pool, q).ServeHTTP(rec, req)

	var chat struct {
		ID int64 `json:"id"`
	}
	_ = decodeJSON(rec, &chat)
	return rec.Code, chat.ID
}

func TestCreateChatConcurrentRequestsCreateOneChat(t *testing.T) {
	pool, q := integrationDB(t)
	alice := createTestUser(t, pool, q, "alice")
	bob := createTestUser(t, pool, q, "bob")

	// Both users ask for the chat at once, so requests race in both directions.
	const requests = 40
	statuses := make([]int, requests)
	chatIDs := make([]int64, requests)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range requests {
		wg.Go(func() {
			from, to := alice, bob
			if i%2 == 1 {
				from, to = bob, alice
			}
			<-start
			statuses[i], chatIDs[i] = requestChat(pool, q, from, to)
		})
	}
	close(start)
	wg.Wait()

	created := 0
	for i := range requests {
		switch statuses[i] {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Errorf("request %d: got status %d, want 200 or 201", i, statuses[i])
		}
		if chatIDs[i] == 0 || chatIDs[i] != chatIDs[0] {
			t.Errorf("request %d: got chat %d, want every request to return chat %d", i, chatIDs[i], chatIDs[0])
		}
	}
	if created != 1 {
		t.Errorf("got %d responses with 201, want exactly 1", created)
	}
	if got := chatCount(t, pool, alice); got != 1 {
		t.Errorf("alice is in %d chats, want 1", got)
	}
	if got := chatCount(t, pool, bob); got != 1 {
		t.Errorf("bob is in %d chats, want 1", got)
	}
	if got := countRows(t, pool, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, chatIDs[0]); got != 2 {
		t.Errorf("chat has %d members, want 2", got)
	}
}

func TestCreateDirectChatAllowsOneChatPerPair(t *testing.T) {
	pool, q := integrationDB(t)
	alice := createTestUser(t, pool, q, "alice")
	bob := createTestUser(t, pool, q, "bob")
	pair := queries.GetDirectChatParams{UserLow: min(alice.ID, bob.ID), UserHigh: max(alice.ID, bob.ID)}

	// Skip the handler's "already exists" check so every call reaches the constraint.
	const attempts = 20
	errs := make([]error, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() {
			<-start
			_, errs[i] = createDirectChat(context.Background(), pool, q, "chat", pair)
		})
	}
	close(start)
	wg.Wait()

	succeeded, rejected := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case isUniqueViolation(err):
			rejected++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 || rejected != attempts-1 {
		t.Errorf("got %d successes and %d unique violations, want 1 and %d", succeeded, rejected, attempts-1)
	}
	// Rejected attempts must roll back completely.
	if got := chatCount(t, pool, alice); got != 1 {
		t.Errorf("alice is in %d chats, want 1", got)
	}
	if got := chatCount(t, pool, bob); got != 1 {
		t.Errorf("bob is in %d chats, want 1", got)
	}
}

func TestCreateDirectChatRollsBackOnFailure(t *testing.T) {
	pool, q := integrationDB(t)
	alice := createTestUser(t, pool, q, "alice")
	chatName := uniqueName("rollback")

	// The second member does not exist, so the transaction fails after the
	// chat and the first member have already been inserted.
	pair := queries.GetDirectChatParams{UserLow: alice.ID, UserHigh: math.MaxInt64}
	_, err := createDirectChat(context.Background(), pool, q, chatName, pair)

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != foreignKeyViolation {
		t.Fatalf("got error %v, want a foreign key violation", err)
	}
	if got := countRows(t, pool, `SELECT count(*) FROM chats WHERE name = $1`, chatName); got != 0 {
		t.Errorf("found %d chats left behind, want 0", got)
	}
	if got := chatCount(t, pool, alice); got != 0 {
		t.Errorf("alice is in %d chats, want 0", got)
	}
}

func TestRegisterRejectsTakenUsernameOrEmail(t *testing.T) {
	pool, q := integrationDB(t)
	name, other := uniqueName("carol"), uniqueName("carol2")
	deleteUserOnCleanup(t, pool, name)
	deleteUserOnCleanup(t, pool, other)
	register := HandlerCreateUser(q)
	payload := func(username, email string) string {
		return fmt.Sprintf(`{"username": %q, "nickname": "C", "email": %q, "password": "long-enough-password"}`, username, email)
	}

	if rec := postJSON(register, payload(name, name+"@example.com")); rec.Code != http.StatusCreated {
		t.Fatalf("first registration: got status %d, want %d", rec.Code, http.StatusCreated)
	}

	tests := []struct {
		name     string
		username string
		email    string
	}{
		{"same username", name, other + "@example.com"},
		{"same email", other, name + "@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postJSON(register, payload(tt.username, tt.email))

			if rec.Code != http.StatusConflict {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusConflict)
			}
			if msg := decodeError(t, rec); msg != "username or email already taken" {
				t.Errorf("got error %q", msg)
			}
		})
	}
}

func TestLoginDoesNotRevealWhichCredentialIsWrong(t *testing.T) {
	pool, q := integrationDB(t)
	name := uniqueName("dave")
	email, password := name+"@example.com", "long-enough-password"
	deleteUserOnCleanup(t, pool, name)
	login := HandleLogin(q, "0123456789abcdef0123456789abcdef")
	credentials := func(email, password string) string {
		return fmt.Sprintf(`{"email": %q, "password": %q}`, email, password)
	}

	registration := fmt.Sprintf(`{"username": %q, "nickname": "D", "email": %q, "password": %q}`, name, email, password)
	if rec := postJSON(HandlerCreateUser(q), registration); rec.Code != http.StatusCreated {
		t.Fatalf("registration: got status %d, want %d", rec.Code, http.StatusCreated)
	}

	wrongPassword := postJSON(login, credentials(email, "wrong-password"))
	unknownEmail := postJSON(login, credentials(uniqueName("nobody")+"@example.com", password))

	for name, rec := range map[string]*httptest.ResponseRecorder{"wrong password": wrongPassword, "unknown email": unknownEmail} {
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: got status %d, want %d", name, rec.Code, http.StatusUnauthorized)
		}
	}
	if wrongPassword.Body.String() != unknownEmail.Body.String() {
		t.Errorf("responses differ: %q vs %q", wrongPassword.Body.String(), unknownEmail.Body.String())
	}

	ok := postJSON(login, credentials(email, password))
	if ok.Code != http.StatusOK {
		t.Fatalf("valid login: got status %d, want %d", ok.Code, http.StatusOK)
	}
	if strings.Contains(ok.Body.String(), "password") {
		t.Errorf("login response mentions a password field: %s", ok.Body.String())
	}
	var response struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(ok, &response); err != nil || response.Token == "" {
		t.Errorf("valid login returned no token (decode error: %v)", err)
	}
}
