package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// What an agent types to learn how to send must lead to `slk message send`,
// never to the TUI (which, without a terminal, only says "could not open TTY").
func TestRefuseTUIPointsAtTheAgentCommands(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		interactive bool
		refused     bool
	}{
		{"unknown word, no terminal", []string{"send", "--help"}, false, true},
		{"unknown word in a terminal", []string{"threads"}, true, true},
		{"bare slk without a terminal", nil, false, true},
		{"bare slk in a terminal starts the TUI", nil, true, false},
		{"an unknown flag in a terminal starts the TUI as before", []string{"--whatever"}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var stderr bytes.Buffer
			code, refused := refuseTUI(c.args, c.interactive, &stderr)
			if refused != c.refused {
				t.Fatalf("refused = %v, want %v", refused, c.refused)
			}
			if !refused {
				if stderr.Len() != 0 || code != 0 {
					t.Fatalf("not refused but code %d, stderr %q", code, stderr.String())
				}
				return
			}
			if code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			if !strings.Contains(stderr.String(), "slk message send <target>") {
				t.Errorf("stderr does not list slk message send:\n%s", stderr.String())
			}
		})
	}
}

func TestHelpListsTheAgentCommands(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	printHelp()
	os.Stdout = stdout
	w.Close()
	out, _ := io.ReadAll(r)
	for _, want := range []string{"Launch the TUI", "slk message send <target>", "SLK_SAFE_MODE"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("slk --help lacks %q", want)
		}
	}
}
