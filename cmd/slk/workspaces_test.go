package main

import (
	"strings"
	"testing"

	"github.com/luoxiu/slk/internal/config"
	slackclient "github.com/luoxiu/slk/internal/slack"
)

// testTokens is two configured workspaces.
func testTokens() []config.OrderedToken {
	return []config.OrderedToken{
		{Slug: "example-workspace", Token: slackclient.Token{TeamID: "T1", TeamName: "Example Inc", Domain: "example"}},
		{Slug: "", Token: slackclient.Token{TeamID: "T2", TeamName: "Side Project", Domain: "side"}},
	}
}

func TestSelectToken_Matches(t *testing.T) {
	cases := []struct {
		workspace string
		wantTeam  string
	}{
		{"example-workspace", "T1"}, // slug
		{"EXAMPLE-Workspace", "T1"}, // case-insensitive
		{"T2", "T2"},                // team ID
		{"side project", "T2"},      // team name
		{"side", "T2"},              // domain
	}
	for _, tc := range cases {
		got, err := selectToken(testTokens(), tc.workspace)
		if err != nil {
			t.Errorf("%q: %v", tc.workspace, err)
			continue
		}
		if got.TeamID != tc.wantTeam {
			t.Errorf("%q: team = %q, want %q", tc.workspace, got.TeamID, tc.wantTeam)
		}
	}
}

func TestSelectToken_EmptyWorkspace(t *testing.T) {
	only := testTokens()[:1]
	got, err := selectToken(only, "")
	if err != nil || got.TeamID != "T1" {
		t.Errorf("single workspace: team = %q, err = %v; want T1, nil", got.TeamID, err)
	}
	if _, err := selectToken(testTokens(), ""); err == nil || !strings.Contains(err.Error(), "--workspace is required") {
		t.Errorf("two workspaces: err = %v, want a --workspace is required error", err)
	}
}

func TestSelectToken_Errors(t *testing.T) {
	if _, err := selectToken(nil, "anything"); err == nil || !strings.Contains(err.Error(), "no workspaces configured") {
		t.Errorf("no tokens: err = %v", err)
	}
	if _, err := selectToken(testTokens(), "nope"); err == nil || !strings.Contains(err.Error(), `workspace "nope" not found`) {
		t.Errorf("unknown workspace: err = %v", err)
	}
	// An unset slug must not match an empty-looking request for it.
	if _, err := selectToken(testTokens()[1:], " "); err == nil {
		t.Error("blank workspace matched a token with an empty slug")
	}
}
