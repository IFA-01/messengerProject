package store

// Integration tests run against a real PostgreSQL and are skipped unless
// TEST_DATABASE_URL is set; see package testdb.

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/testdb"
)

const foreignKeyViolationCode = "23503"

func integrationStore(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.Open(t)
	return New(pool), pool
}

func TestCreateUserAndLookups(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	name := testdb.UniqueName("erin")
	testdb.DeleteUserOnCleanup(t, pool, name)
	newUser := models.NewUser{Username: name, Nickname: "Erin", Email: name + "@example.com", PasswordHash: "stored-hash"}

	created, err := store.CreateUser(ctx, newUser)
	if err != nil {
		t.Fatalf("CreateUser returned error: %v", err)
	}
	if created.ID == 0 || created.Username != name || created.Nickname != "Erin" || created.CreatedAt.IsZero() {
		t.Errorf("got user %+v", created)
	}

	byID, err := store.GetUserByID(ctx, created.ID)
	if err != nil || byID.Username != name {
		t.Errorf("GetUserByID: got %+v and error %v", byID, err)
	}
	byUsername, err := store.GetUserByUsername(ctx, name)
	if err != nil || byUsername.ID != created.ID {
		t.Errorf("GetUserByUsername: got %+v and error %v", byUsername, err)
	}
	byEmail, passwordHash, err := store.GetUserByEmail(ctx, newUser.Email)
	if err != nil || byEmail.ID != created.ID || passwordHash != "stored-hash" {
		t.Errorf("GetUserByEmail: got %+v, hash %q and error %v", byEmail, passwordHash, err)
	}
}

func TestCreateUserRejectsTakenUsernameOrEmail(t *testing.T) {
	store, pool := integrationStore(t)
	existing := testdb.CreateUser(t, pool, "frank")
	other := testdb.UniqueName("frank2")
	testdb.DeleteUserOnCleanup(t, pool, other)

	tests := []struct {
		name    string
		newUser models.NewUser
	}{
		{"same username", models.NewUser{Username: existing.Username, Email: other + "@example.com", PasswordHash: "x"}},
		{"same email", models.NewUser{Username: other, Email: existing.Email, PasswordHash: "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := store.CreateUser(context.Background(), tt.newUser)

			if !errors.Is(err, models.ErrUserExists) {
				t.Errorf("got error %v, want ErrUserExists", err)
			}
		})
	}
}

func TestMissingRowsBecomeNotFoundErrors(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")
	missing := testdb.UniqueName("missing")

	_, errByID := store.GetUserByID(ctx, math.MaxInt64)
	_, errByUsername := store.GetUserByUsername(ctx, missing)
	_, _, errByEmail := store.GetUserByEmail(ctx, missing+"@example.com")
	_, errChat := store.GetChatByID(ctx, math.MaxInt64)
	_, errDirect := store.GetDirectChat(ctx, alice.ID, bob.ID)

	tests := []struct {
		name string
		got  error
		want error
	}{
		{"GetUserByID", errByID, models.ErrUserNotFound},
		{"GetUserByUsername", errByUsername, models.ErrUserNotFound},
		{"GetUserByEmail", errByEmail, models.ErrUserNotFound},
		{"GetChatByID", errChat, models.ErrChatNotFound},
		{"GetDirectChat", errDirect, models.ErrChatNotFound},
	}
	for _, tt := range tests {
		if !errors.Is(tt.got, tt.want) {
			t.Errorf("%s: got error %v, want %v", tt.name, tt.got, tt.want)
		}
	}
}

func TestDirectChatIsSharedByBothUsers(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")
	carol := testdb.CreateUser(t, pool, "carol")

	// Bob has the larger ID; passing him first checks that the order does not matter.
	chat, err := store.CreateDirectChat(ctx, "alice-bob", bob.ID, alice.ID)
	if err != nil {
		t.Fatalf("CreateDirectChat returned error: %v", err)
	}
	if chat.ID == 0 || chat.Name != "alice-bob" || chat.IsGroup {
		t.Errorf("got chat %+v", chat)
	}

	for _, pair := range [][2]int64{{alice.ID, bob.ID}, {bob.ID, alice.ID}} {
		found, err := store.GetDirectChat(ctx, pair[0], pair[1])
		if err != nil || found.ID != chat.ID {
			t.Errorf("GetDirectChat(%d, %d): got chat %d and error %v, want chat %d", pair[0], pair[1], found.ID, err, chat.ID)
		}
		_, err = store.CreateDirectChat(ctx, "again", pair[0], pair[1])
		if !errors.Is(err, models.ErrChatExists) {
			t.Errorf("second CreateDirectChat(%d, %d): got error %v, want ErrChatExists", pair[0], pair[1], err)
		}
	}

	for _, tt := range []struct {
		user testdb.User
		want bool
	}{{alice, true}, {bob, true}, {carol, false}} {
		isMember, err := store.IsChatMember(ctx, chat.ID, tt.user.ID)
		if err != nil || isMember != tt.want {
			t.Errorf("IsChatMember(%s): got %v and error %v, want %v", tt.user.Username, isMember, err, tt.want)
		}
	}

	chats, err := store.ListUserChats(ctx, alice.ID)
	if err != nil || len(chats) != 1 || chats[0].ID != chat.ID {
		t.Errorf("ListUserChats(alice): got %+v and error %v", chats, err)
	}
	chats, err = store.ListUserChats(ctx, carol.ID)
	if err != nil || chats == nil || len(chats) != 0 {
		t.Errorf("ListUserChats(carol): got %#v and error %v, want an empty non-nil slice", chats, err)
	}
}

func TestCreateDirectChatAllowsOneChatPerPair(t *testing.T) {
	store, pool := integrationStore(t)
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")

	// No "already exists" check runs first, so every call reaches the constraint.
	const attempts = 20
	errs := make([]error, attempts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range attempts {
		wg.Go(func() {
			<-start
			_, errs[i] = store.CreateDirectChat(context.Background(), "chat", alice.ID, bob.ID)
		})
	}
	close(start)
	wg.Wait()

	succeeded, rejected := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, models.ErrChatExists):
			rejected++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if succeeded != 1 || rejected != attempts-1 {
		t.Errorf("got %d successes and %d ErrChatExists, want 1 and %d", succeeded, rejected, attempts-1)
	}
	// Rejected attempts must roll back completely.
	if got := testdb.ChatCount(t, pool, alice.ID); got != 1 {
		t.Errorf("alice is in %d chats, want 1", got)
	}
	if got := testdb.ChatCount(t, pool, bob.ID); got != 1 {
		t.Errorf("bob is in %d chats, want 1", got)
	}
}

func TestCreateDirectChatRollsBackOnFailure(t *testing.T) {
	store, pool := integrationStore(t)
	alice := testdb.CreateUser(t, pool, "alice")
	chatName := testdb.UniqueName("rollback")

	// The second member does not exist, so the transaction fails after the
	// chat and the first member have already been inserted.
	_, err := store.CreateDirectChat(context.Background(), chatName, alice.ID, math.MaxInt64)

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != foreignKeyViolationCode {
		t.Fatalf("got error %v, want a foreign key violation", err)
	}
	var domainErr *models.Error
	if errors.As(err, &domainErr) {
		t.Errorf("a database failure was reported as the domain error %q", domainErr.Message)
	}
	if got := testdb.Count(t, pool, `SELECT count(*) FROM chats WHERE name = $1`, chatName); got != 0 {
		t.Errorf("found %d chats left behind, want 0", got)
	}
	if got := testdb.ChatCount(t, pool, alice.ID); got != 0 {
		t.Errorf("alice is in %d chats, want 0", got)
	}
}

func TestMessagesAreListedInOrder(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	alice := testdb.CreateUser(t, pool, "alice")
	bob := testdb.CreateUser(t, pool, "bob")
	chat, err := store.CreateDirectChat(ctx, "alice-bob", alice.ID, bob.ID)
	if err != nil {
		t.Fatalf("create chat: %v", err)
	}

	messages, err := store.ListChatMessages(ctx, chat.ID)
	if err != nil || messages == nil || len(messages) != 0 {
		t.Errorf("new chat: got %#v and error %v, want an empty non-nil slice", messages, err)
	}

	first, err := store.CreateMessage(ctx, chat.ID, alice.ID, "first")
	if err != nil {
		t.Fatalf("CreateMessage returned error: %v", err)
	}
	if first.ID == 0 || first.ChatID != chat.ID || first.SenderID != alice.ID || first.CreatedAt.IsZero() {
		t.Errorf("got message %+v", first)
	}
	if _, err := store.CreateMessage(ctx, chat.ID, bob.ID, "second"); err != nil {
		t.Fatalf("CreateMessage returned error: %v", err)
	}

	messages, err = store.ListChatMessages(ctx, chat.ID)
	if err != nil {
		t.Fatalf("ListChatMessages returned error: %v", err)
	}
	if len(messages) != 2 || messages[0].Content != "first" || messages[1].Content != "second" {
		t.Errorf("got messages %+v, want first then second", messages)
	}
}
