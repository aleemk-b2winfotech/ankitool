//go:build !linux

package portinfo

import "context"

// find is not implemented outside Linux.
func (Inspector) find(int) ([]Owner, error) { return nil, ErrUnsupported }

// stop is not implemented outside Linux.
func (Inspector) stop(context.Context, int, int, StopOptions) error { return ErrUnsupported }
