package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// What an agent types to learn how to send must lead to `slk message send`.
func TestUnknownCommandPointsAtTheCommands(t *testing.T) {
	for _, args := range [][]string{{"send", "--help"}, {"threads"}, {"--whatever"}} {
		var stderr bytes.Buffer
		if code := unknownCommand(args, &stderr); code != 1 {
			t.Errorf("%v: code = %d, want 1", args, code)
		}
		if !strings.Contains(stderr.String(), "slk message send <target>") {
			t.Errorf("%v: stderr does not list slk message send:\n%s", args, stderr.String())
		}
	}
}

func TestHelpListsTheCommands(t *testing.T) {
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
	for _, want := range []string{"slk --add-workspace", "slk message send <target>", "SLK_SAFE_MODE"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("slk --help lacks %q", want)
		}
	}
	if strings.Contains(string(out), "TUI") {
		t.Error("slk --help still speaks of the TUI")
	}
}
