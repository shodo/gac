package app

import "fmt"

const (
	invalidResourceURNMessage    = "invalid resource URN"
	resourceNotFoundMessage      = "resource not found"
	resourceAlreadyExistsMessage = "resource already exists"
	invalidAttributeNameMessage  = "invalid attribute name"
	invalidAttributeValueMessage = "invalid attribute value"
)

// ErrorKind says what kind of failure an Error is, so that each caller can map it to its own
// protocol (an HTTP status, for the handler).
type ErrorKind int

// Kinds of failure an Error can carry. The zero value is not a valid kind.
const (
	KindInvalidInput ErrorKind = iota + 1
	KindNotFound
	KindAlreadyExists
)

// Error is a failure the caller can act on: a kind, a public message that never echoes the input,
// and the cause, for logs.
type Error struct {
	kind    ErrorKind
	message string
	cause   error
}

// NewError builds an actionable error with the given kind, public message and optional cause.
func NewError(kind ErrorKind, message string, cause error) (*Error, error) {
	if kind != KindInvalidInput && kind != KindNotFound && kind != KindAlreadyExists {
		return nil, fmt.Errorf("invalid error kind %d", kind)
	}
	if message == "" {
		return nil, fmt.Errorf("error message is required")
	}
	return &Error{kind: kind, message: message, cause: cause}, nil
}

// Kind tells what kind of failure the error is.
func (e *Error) Kind() ErrorKind { return e.kind }

// Message is the public text of the error, safe to return to the caller.
func (e *Error) Message() string { return e.message }

// Error returns the public message, followed by the cause when there is one.
func (e *Error) Error() string {
	if e.cause == nil {
		return e.message
	}
	return e.message + ": " + e.cause.Error()
}

// Unwrap returns the cause so errors.Is and errors.As can match it.
func (e *Error) Unwrap() error { return e.cause }
