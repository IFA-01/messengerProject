package service

import (
	"context"
	"errors"

	"github.com/IFA-01/messenger/internal/models"
)

var errStoreDown = errors.New("store is down")

// fakeStore is an in-memory stand-in for the PostgreSQL store. It follows the
// same contract: the same domain errors for missing and duplicate rows.
type fakeStore struct {
	users          []models.User
	passwordHashes map[int64]string
	chats          []models.Chat
	directChats    map[[2]int64]int64 // ordered pair of user IDs -> chat ID
	members        map[int64][]int64  // chat ID -> user IDs
	messages       []models.Message
	lastID         int64

	// failure makes every call return this error.
	failure error
	// loseCreateRace makes CreateDirectChat behave as if a concurrent request
	// created the chat first.
	loseCreateRace bool
	// createDirectChatCalls counts calls to CreateDirectChat.
	createDirectChatCalls int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		passwordHashes: map[int64]string{},
		directChats:    map[[2]int64]int64{},
		members:        map[int64][]int64{},
	}
}

func (f *fakeStore) nextID() int64 {
	f.lastID++
	return f.lastID
}

func pairKey(userA, userB int64) [2]int64 {
	return [2]int64{min(userA, userB), max(userA, userB)}
}

// addUser inserts a user directly, bypassing registration.
func (f *fakeStore) addUser(username string) models.User {
	user, _ := f.CreateUser(context.Background(), models.NewUser{
		Username:     username,
		Nickname:     username,
		Email:        username + "@example.com",
		PasswordHash: "not-a-real-hash",
	})
	return user
}

func (f *fakeStore) CreateUser(_ context.Context, newUser models.NewUser) (models.User, error) {
	if f.failure != nil {
		return models.User{}, f.failure
	}
	for _, existing := range f.users {
		if existing.Username == newUser.Username || existing.Email == newUser.Email {
			return models.User{}, models.ErrUserExists
		}
	}
	user := models.User{
		ID:       f.nextID(),
		Username: newUser.Username,
		Nickname: newUser.Nickname,
		Email:    newUser.Email,
	}
	f.users = append(f.users, user)
	f.passwordHashes[user.ID] = newUser.PasswordHash
	return user, nil
}

func (f *fakeStore) findUser(match func(models.User) bool) (models.User, error) {
	if f.failure != nil {
		return models.User{}, f.failure
	}
	for _, user := range f.users {
		if match(user) {
			return user, nil
		}
	}
	return models.User{}, models.ErrUserNotFound
}

func (f *fakeStore) GetUserByID(_ context.Context, id int64) (models.User, error) {
	return f.findUser(func(u models.User) bool { return u.ID == id })
}

func (f *fakeStore) GetUserByUsername(_ context.Context, username string) (models.User, error) {
	return f.findUser(func(u models.User) bool { return u.Username == username })
}

func (f *fakeStore) GetUserByEmail(_ context.Context, email string) (models.User, string, error) {
	user, err := f.findUser(func(u models.User) bool { return u.Email == email })
	if err != nil {
		return models.User{}, "", err
	}
	return user, f.passwordHashes[user.ID], nil
}

func (f *fakeStore) GetChatByID(_ context.Context, id int64) (models.Chat, error) {
	if f.failure != nil {
		return models.Chat{}, f.failure
	}
	for _, chat := range f.chats {
		if chat.ID == id {
			return chat, nil
		}
	}
	return models.Chat{}, models.ErrChatNotFound
}

func (f *fakeStore) GetDirectChat(ctx context.Context, userA, userB int64) (models.Chat, error) {
	if f.failure != nil {
		return models.Chat{}, f.failure
	}
	chatID, ok := f.directChats[pairKey(userA, userB)]
	if !ok {
		return models.Chat{}, models.ErrChatNotFound
	}
	return f.GetChatByID(ctx, chatID)
}

func (f *fakeStore) insertDirectChat(name string, userA, userB int64) models.Chat {
	chat := models.Chat{ID: f.nextID(), Name: name}
	f.chats = append(f.chats, chat)
	f.directChats[pairKey(userA, userB)] = chat.ID
	f.members[chat.ID] = []int64{userA, userB}
	return chat
}

func (f *fakeStore) CreateDirectChat(_ context.Context, name string, userA, userB int64) (models.Chat, error) {
	f.createDirectChatCalls++
	if f.failure != nil {
		return models.Chat{}, f.failure
	}
	if f.loseCreateRace {
		f.insertDirectChat("created by the other request", userA, userB)
		return models.Chat{}, models.ErrChatExists
	}
	if _, exists := f.directChats[pairKey(userA, userB)]; exists {
		return models.Chat{}, models.ErrChatExists
	}
	return f.insertDirectChat(name, userA, userB), nil
}

func (f *fakeStore) ListUserChats(_ context.Context, userID int64) ([]models.Chat, error) {
	if f.failure != nil {
		return nil, f.failure
	}
	chats := []models.Chat{}
	for _, chat := range f.chats {
		for _, memberID := range f.members[chat.ID] {
			if memberID == userID {
				chats = append(chats, chat)
			}
		}
	}
	return chats, nil
}

func (f *fakeStore) IsChatMember(_ context.Context, chatID, userID int64) (bool, error) {
	if f.failure != nil {
		return false, f.failure
	}
	for _, memberID := range f.members[chatID] {
		if memberID == userID {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeStore) CreateMessage(_ context.Context, chatID, senderID int64, content string) (models.Message, error) {
	if f.failure != nil {
		return models.Message{}, f.failure
	}
	message := models.Message{ID: f.nextID(), ChatID: chatID, SenderID: senderID, Content: content}
	f.messages = append(f.messages, message)
	return message, nil
}

func (f *fakeStore) ListChatMessages(_ context.Context, chatID int64) ([]models.Message, error) {
	if f.failure != nil {
		return nil, f.failure
	}
	messages := []models.Message{}
	for _, message := range f.messages {
		if message.ChatID == chatID {
			messages = append(messages, message)
		}
	}
	return messages, nil
}
