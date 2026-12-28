package version

import (
	"testing"
)

func TestLine(t *testing.T) {
	got := Line("v1.2.3", "abc1234", "2026-01-02T03:04:05Z")
	want := "slk v1.2.3 (commit abc1234, built 2026-01-02T03:04:05Z)"
	if got != want {
		t.Errorf("Line() = %q, want %q", got, want)
	}
}
