//go:build !unix

package safeio

import "os"

func openFileSafe(root *os.Root, name string, _ bool) (*os.File, error) {
	return root.Open(name)
}
