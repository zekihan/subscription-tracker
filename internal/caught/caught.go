// Package caught turns a panic into an error, so that a mistake in one request
// doesn't take the process down.
package caught

import (
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
)

// Err is what a panic becomes.
var Err = errors.New("panic")

// Do runs run and returns its error, or one for its panic.
func Do(run func() error) (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = Error(value)
		}
	}()

	return run()
}

// Error describes a recovered panic for the log. A value that isn't an error
// of the runtime could hold what the owner recorded, so only its type is named.
func Error(value any) error {
	failure, ok := value.(runtime.Error)
	if !ok {
		return fmt.Errorf("%w: %T\n%s", Err, value, debug.Stack())
	}

	return fmt.Errorf("%w: %w\n%s", Err, failure, debug.Stack())
}
