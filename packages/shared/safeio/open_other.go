//go:build !unix

package safeio

import "os"

func openFileSafe(path string, _ bool) (*os.File, error) {
	return os.Open(path)
}
