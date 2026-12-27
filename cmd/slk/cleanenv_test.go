package main

import (
	"slices"
	"testing"
)

func TestWithoutLeakyEnv(t *testing.T) {
	kept, dropped := withoutLeakyEnv([]string{"HOME=/h", "GODEBUG=http2debug=2", "SSL_CERT_FILE=/ca", "GODEBUGX=1"})
	if want := []string{"HOME=/h", "GODEBUGX=1"}; !dropped || !slices.Equal(kept, want) {
		t.Fatalf("kept %q, dropped %v; want %q, true", kept, dropped, want)
	}
	if _, dropped := withoutLeakyEnv([]string{"HOME=/h"}); dropped {
		t.Fatal("dropped with nothing to drop: slk would restart forever")
	}
}
