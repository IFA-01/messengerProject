package models

// ErrorKind classifies an expected failure. The HTTP layer maps each kind to a status code.
type ErrorKind int

const (
	KindInvalid ErrorKind = iota + 1
	KindUnauthorized
	KindForbidden
	KindNotFound
	KindConflict
)

// Error is an expected failure whose message is safe to show to the client.
// Any other error is treated as internal and never shown.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

var (
	ErrMissingRegistrationFields = &Error{Kind: KindInvalid, Message: "username, email and password are required"}
	ErrEmptyMessage              = &Error{Kind: KindInvalid, Message: "content is required"}
	ErrChatWithYourself          = &Error{Kind: KindInvalid, Message: "cannot create chat with yourself"}

	// ErrInvalidCredentials covers both an unknown email and a wrong password,
	// so a client cannot tell which emails are registered.
	ErrInvalidCredentials = &Error{Kind: KindUnauthorized, Message: "invalid email or password"}

	ErrNotChatMember = &Error{Kind: KindForbidden, Message: "you are not a member of this chat"}

	ErrUserNotFound = &Error{Kind: KindNotFound, Message: "user not found"}
	ErrChatNotFound = &Error{Kind: KindNotFound, Message: "chat not found"}

	ErrUserExists = &Error{Kind: KindConflict, Message: "username or email already taken"}
	// ErrChatExists means the two users already have a direct chat.
	ErrChatExists = &Error{Kind: KindConflict, Message: "chat already exists"}
)
