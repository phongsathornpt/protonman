package testutil

import "io"

// CountCloseReadCloser wraps an io.Reader with a programmable Close hook and
// error for stream-lifecycle tests.
type CountCloseReadCloser struct {
	io.Reader
	Err     error
	OnClose func()
}

func (c *CountCloseReadCloser) Close() error {
	if c.OnClose != nil {
		c.OnClose()
	}
	return c.Err
}
