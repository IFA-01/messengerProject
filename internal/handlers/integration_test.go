package handlers

// Integration tests exercise the whole stack: handler -> service -> store ->
// PostgreSQL. They are skipped unless TEST_DATABASE_URL is set; see package testdb.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IFA-01/messenger/internal/service"
	"github.com/IFA-01/messenger/internal/store"
	"github.com/IFA-01/messenger/internal/testdb"
)

const integrationSecret = "0123456789abcdef0123456789abcdef"

func integrationHandler(t *testing.T) (*Handler, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Open(t)
	st := store.New(pool)
	return New(
		service.NewUserService(st, integrationSecret),
		service.NewChatService(st),
		service.NewMessageService(st),
	), pool
}

func decodeJSON(rec *httptest.ResponseRecorder, v any) error {
	return json.Unmarshal(rec.Body.Bytes(), v)
}

// call runs a handler with a JSON body. userID 0 means an unauthenticated request.
func call(handler http.HandlerFunc, userID int64, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if userID != 0 {
		req = withUserID(req, userID)
	}
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// requestChat asks for a chat with `to` on behalf of `from` and returns the
// status and chat ID. It reports nothing itself, so it is safe in goroutines.
func requestChat(h *Handler, from, to testdb.User) (int, int64) {
	body := fmt.Sprintf(`{"username": %q, "name": %q}`, to.Username, from.Username+"-"+to.Username)
	rec := call(h.CreateChat, from.ID, body)

	var chat struct {
		ID int64 `json:"id"`
	}
	_ = decodeJSON(rec, &chat)
	return rec.Code, chat.ID
}

func TestCreateChatConcurrentRequestsCreateOneChat(t *testing.T) {
	h, pool := integrationHandler(t)
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")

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
			statuses[i], chatIDs[i] = requestChat(h, from, to)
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
	if got := testdb.ChatCount(t, pool, alice.ID); got != 1 {
		t.Errorf("alice is in %d chats, want 1", got)
	}
	if got := testdb.ChatCount(t, pool, bob.ID); got != 1 {
		t.Errorf("bob is in %d chats, want 1", got)
	}
	if got := testdb.Count(t, pool, `SELECT count(*) FROM chat_members WHERE chat_id = $1`, chatIDs[0]); got != 2 {
		t.Errorf("chat has %d members, want 2", got)
	}
}

func TestRegisterRejectsTakenUsernameOrEmail(t *testing.T) {
	h, pool := integrationHandler(t)
	name, other := testdb.UniqueName("carol"), testdb.UniqueName("carol2")
	testdb.DeleteUserOnCleanup(t, pool, name)
	testdb.DeleteUserOnCleanup(t, pool, other)
	payload := func(username, email string) string {
		return fmt.Sprintf(`{"username": %q, "nickname": "C", "email": %q, "password": "long-enough-password"}`, username, email)
	}

	first := call(h.CreateUser, 0, payload(name, name+"@example.com"))
	if first.Code != http.StatusCreated {
		t.Fatalf("first registration: got status %d, want %d", first.Code, http.StatusCreated)
	}
	if strings.Contains(first.Body.String(), "password") {
		t.Errorf("registration response mentions a password field: %s", first.Body.String())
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
			rec := call(h.CreateUser, 0, payload(tt.username, tt.email))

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
	h, pool := integrationHandler(t)
	name := testdb.UniqueName("dave")
	email, password := name+"@example.com", "long-enough-password"
	testdb.DeleteUserOnCleanup(t, pool, name)
	credentials := func(email, password string) string {
		return fmt.Sprintf(`{"email": %q, "password": %q}`, email, password)
	}

	registration := fmt.Sprintf(`{"username": %q, "nickname": "D", "email": %q, "password": %q}`, name, email, password)
	if rec := call(h.CreateUser, 0, registration); rec.Code != http.StatusCreated {
		t.Fatalf("registration: got status %d, want %d", rec.Code, http.StatusCreated)
	}

	wrongPassword := call(h.Login, 0, credentials(email, "wrong-password"))
	unknownEmail := call(h.Login, 0, credentials(testdb.UniqueName("nobody")+"@example.com", password))

	for name, rec := range map[string]*httptest.ResponseRecorder{"wrong password": wrongPassword, "unknown email": unknownEmail} {
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: got status %d, want %d", name, rec.Code, http.StatusUnauthorized)
		}
	}
	if wrongPassword.Body.String() != unknownEmail.Body.String() {
		t.Errorf("responses differ: %q vs %q", wrongPassword.Body.String(), unknownEmail.Body.String())
	}

	ok := call(h.Login, 0, credentials(email, password))
	if ok.Code != http.StatusOK {
		t.Fatalf("valid login: got status %d, want %d", ok.Code, http.StatusOK)
	}
	if strings.Contains(ok.Body.String(), "password") {
		t.Errorf("login response mentions a password field: %s", ok.Body.String())
	}
	var response struct {
		Token string `json:"token"`
		User  struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	if err := decodeJSON(ok, &response); err != nil || response.Token == "" || response.User.Username != name {
		t.Errorf("valid login returned %s (decode error: %v)", ok.Body.String(), err)
	}
}

func TestConversationBetweenTwoUsers(t *testing.T) {
	h, pool := integrationHandler(t)
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")
	carol := testdb.CreateUser(t, pool, "carol")

	// chi supplies the {chatID} URL parameter that ListMessages reads.
	listMessages := func(userID, chatID int64) *httptest.ResponseRecorder {
		router := chi.NewRouter()
		router.Get("/v1/messages/{chatID}", func(w http.ResponseWriter, r *http.Request) {
			h.ListMessages(w, withUserID(r, userID))
		})
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/v1/messages/%d", chatID), nil))
		return rec
	}

	// A user without chats gets an empty list, not null.
	if body := strings.TrimSpace(call(h.ListChats, alice.ID, "").Body.String()); body != `{"chats":[]}` {
		t.Errorf("chats of a new user: got %s, want an empty list", body)
	}

	status, chatID := requestChat(h, alice, bob)
	if status != http.StatusCreated {
		t.Fatalf("create chat: got status %d, want %d", status, http.StatusCreated)
	}

	if body := strings.TrimSpace(listMessages(alice.ID, chatID).Body.String()); body != `{"messages":[]}` {
		t.Errorf("messages of a new chat: got %s, want an empty list", body)
	}

	for _, message := range []struct {
		senderID int64
		content  string
	}{{alice.ID, "hi bob"}, {bob.ID, "hi alice"}} {
		body := fmt.Sprintf(`{"chat_id": %d, "content": %q}`, chatID, message.content)
		if rec := call(h.CreateMessage, message.senderID, body); rec.Code != http.StatusCreated {
			t.Fatalf("send %q: got status %d, want %d", message.content, rec.Code, http.StatusCreated)
		}
	}

	var listed struct {
		Messages []struct {
			SenderID int64  `json:"sender_id"`
			Content  string `json:"content"`
		} `json:"messages"`
	}
	rec := listMessages(bob.ID, chatID)
	if err := decodeJSON(rec, &listed); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list messages: status %d, decode error %v", rec.Code, err)
	}
	if len(listed.Messages) != 2 || listed.Messages[0].Content != "hi bob" || listed.Messages[1].SenderID != bob.ID {
		t.Errorf("got messages %+v, want alice's then bob's", listed.Messages)
	}

	// Carol is not in the chat: she can neither read nor post.
	if rec := listMessages(carol.ID, chatID); rec.Code != http.StatusForbidden {
		t.Errorf("outsider reading: got status %d, want %d", rec.Code, http.StatusForbidden)
	}
	outsiderPost := call(h.CreateMessage, carol.ID, fmt.Sprintf(`{"chat_id": %d, "content": "let me in"}`, chatID))
	if outsiderPost.Code != http.StatusForbidden {
		t.Errorf("outsider posting: got status %d, want %d", outsiderPost.Code, http.StatusForbidden)
	}
	missingChat := call(h.CreateMessage, alice.ID, `{"chat_id": 9223372036854775807, "content": "hello"}`)
	if missingChat.Code != http.StatusNotFound {
		t.Errorf("posting to a missing chat: got status %d, want %d", missingChat.Code, http.StatusNotFound)
	}
}
