package config

import "fmt"

// InputError marks a configuration error caused by what the user asked for (an unknown key, an
// invalid value), as opposed to an I/O failure while reading or writing the file. The CLI maps
// it to the user-input exit code.
type InputError struct{ err error }

// Error implements error.
func (e *InputError) Error() string { return e.err.Error() }

// Unwrap lets errors.Is/As see through the wrapper.
func (e *InputError) Unwrap() error { return e.err }

func inputErrorf(format string, args ...any) error {
	return &InputError{err: fmt.Errorf(format, args...)}
}
