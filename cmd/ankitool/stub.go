package main

import "errors"

// errNotImplemented is returned by commands that are not built yet.
// Delete this file once every command is implemented.
func errNotImplemented(name string) error {
	return errors.New(name + ": not implemented yet")
}
