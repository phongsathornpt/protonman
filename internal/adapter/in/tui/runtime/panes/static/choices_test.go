package static

import "testing"

func TestClampStep(t *testing.T) {
	if got := ClampStep(0, -1, 3); got != 0 {
		t.Fatalf("got %d", got)
	}
	if got := ClampStep(2, 1, 3); got != 2 {
		t.Fatalf("got %d", got)
	}
	if got := ClampStep(1, 1, 3); got != 2 {
		t.Fatalf("got %d", got)
	}
	if got := ClampStep(5, 0, 0); got != 0 {
		t.Fatalf("got %d", got)
	}
}
