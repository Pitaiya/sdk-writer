// Package owner holds the rule shared by every file the library edits: the
// fields belong to the user. A change may fill in a field that is missing and
// may repeat the value that is already there, but replacing a different value
// fails with ErrHumanOwned unless the caller passes Override, which is for
// changes the user asked for.
package owner

import (
	"errors"
	"fmt"
)

// ErrHumanOwned is returned when a change would replace a value the user
// declared.
var ErrHumanOwned = errors.New("field is declared by the user")

// Option adjusts a setter.
type Option func(*options)

type options struct{ override bool }

// Override lets a setter replace a value the user declared. Use it only for a
// change the user asked for.
func Override() Option { return func(o *options) { o.override = true } }

// Overrides reports whether the options include Override.
func Overrides(opts []Option) bool {
	var o options
	for _, opt := range opts {
		opt(&o)
	}
	return o.override
}

// Refuse is the error for replacing the user's value of field.
func Refuse(field string) error { return fmt.Errorf("%w: %s", ErrHumanOwned, field) }
