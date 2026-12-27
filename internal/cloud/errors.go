package cloud

import (
	"errors"
	"time"
)

var (
	// ErrLogin means that the vendor refused the login. Only the user can fix
	// that, so callers must stop sending requests.
	ErrLogin = errors.New("the login was refused, connect the account again")

	// ErrSession means that a data request was refused. A new session may help.
	ErrSession = errors.New("the session was refused")

	errBudget = errors.New("request limit of this sync reached")
)

// RefusedError is a well-formed refusal of one request. Repeating the request
// does not help, but other requests can still work.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// TransientError is worth a retry. Its text never contains a URL or a body,
// because both can hold secrets.
type TransientError struct {
	Reason     string
	RetryAfter time.Duration
}

func (e *TransientError) Error() string { return e.Reason }
