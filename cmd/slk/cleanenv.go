package main

import (
	"fmt"
	"os"
	"strings"
	"syscall"

	slackclient "github.com/gammons/slk/internal/slack"
)

// leakyEnv are variables Go itself obeys that make a program print its HTTP
// headers (GODEBUG=http2debug=2) or trust another certificate authority. The
// keychain hands the login to a signed slk whoever starts it, so whoever
// starts it must not be able to make it pass the login on.
var leakyEnv = []string{"GODEBUG", "SSL_CERT_FILE", "SSL_CERT_DIR"}

// dropLeakyEnv restarts a signed build without those variables. Unsetting
// them would be too late: Go reads GODEBUG before main.
func dropLeakyEnv() {
	env, dropped := withoutLeakyEnv(os.Environ())
	if !dropped || !slackclient.SignedBuild() {
		return
	}
	exe, err := os.Executable()
	if err == nil {
		err = syscall.Exec(exe, os.Args, env) // returns only on failure
	}
	fmt.Fprintf(os.Stderr, "slk: could not restart without %s: %v\n", strings.Join(leakyEnv, ", "), err)
	os.Exit(1)
}

func withoutLeakyEnv(env []string) (kept []string, dropped bool) {
next:
	for _, kv := range env {
		for _, name := range leakyEnv {
			if strings.HasPrefix(kv, name+"=") {
				dropped = true
				continue next
			}
		}
		kept = append(kept, kv)
	}
	return kept, dropped
}
