package config

import (
	"os"
	"path/filepath"
	"testing"
)

// A config.toml written for the terminal client keeps loading: what the
// commands do not read is ignored, whatever its type.
func TestLoadIgnoresTerminalClientSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := []byte(`
[general]
default_workspace = "work"
use_slack_sections = true
image_loading = "confirm"

[appearance]
theme = "dracula"
max_image_rows = 20

[sections.Alerts]
channels = ["*-alerts"]
order = 1

[theme]
primary = "#4A9EFF"

[workspaces.work]
team_id = "T01ABCDEF"
version_ts = "1795162663"

[[workspaces.work.suppress]]
author = "U1"
`)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.General.DefaultWorkspace != "work" || cfg.Workspaces["work"].TeamID != "T01ABCDEF" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadConfigMissingFile(t *testing.T) {
	cfg, err := Load("/nonexistent/path/config.toml")
	if err != nil {
		t.Fatal("expected no error for missing file, got:", err)
	}
	if cfg.General.DefaultWorkspace != "" || len(cfg.Workspaces) != 0 {
		t.Errorf("cfg = %+v, want an empty one", cfg)
	}
}

func TestLoadWorkspacesLegacyTeamIDKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.T01ABCDEF]
theme = "dracula"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ws, ok := cfg.Workspaces["T01ABCDEF"]
	if !ok {
		t.Fatalf("expected workspace key T01ABCDEF, got %v", cfg.Workspaces)
	}
	if ws.TeamID != "T01ABCDEF" {
		t.Errorf("TeamID = %q, want T01ABCDEF (synthesized from key)", ws.TeamID)
	}
}

func TestLoadWorkspacesSlugKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.work]
team_id = "T01ABCDEF"
theme = "dracula"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ws, ok := cfg.Workspaces["work"]
	if !ok {
		t.Fatalf("expected workspace key 'work', got %v", cfg.Workspaces)
	}
	if ws.TeamID != "T01ABCDEF" {
		t.Errorf("TeamID = %q, want T01ABCDEF", ws.TeamID)
	}
}

func TestLoadWorkspacesMissingTeamIDOnSlugKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.work]
theme = "dracula"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for non-team-ID slug key with no team_id field")
	}
}

func TestLoadPrefersNamedBlockOverTeamIDBlock(t *testing.T) {
	// The terminal client could leave a second block, keyed by team ID,
	// next to the one the user named. The name wins and the file loads.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.my-company]
team_id = "T01ABCDEF"
theme = "nord"

[workspaces.T01ABCDEF]
version_ts = "1795162663"
sidebar_width = 28
theme = "dracula"

[workspaces.other]
team_id = "T02OOOOOO"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := cfg.Workspaces["T01ABCDEF"]; ok {
		t.Fatalf("team-id block still present: %+v", cfg.Workspaces)
	}
	ws, ok := cfg.Workspaces["my-company"]
	if !ok {
		t.Fatalf("named workspace missing: %+v", cfg.Workspaces)
	}
	if ws.TeamID != "T01ABCDEF" {
		t.Fatalf("workspace = %+v, want team T01ABCDEF", ws)
	}
	if other := cfg.Workspaces["other"]; other.TeamID != "T02OOOOOO" {
		t.Fatalf("other workspace = %+v", other)
	}
}

func TestLoadWorkspacesDuplicateTeamID(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.work]
team_id = "T01ABCDEF"

[workspaces.also-work]
team_id = "T01ABCDEF"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for duplicate team_id across slugs")
	}
}

func TestLoadWorkspacesMixedKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.work]
team_id = "T01ABCDEF"
theme = "dracula"

[workspaces.T02LEGACY]
theme = "tokyo night"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Workspaces["work"].TeamID != "T01ABCDEF" {
		t.Errorf("slug-keyed TeamID = %q", cfg.Workspaces["work"].TeamID)
	}
	if cfg.Workspaces["T02LEGACY"].TeamID != "T02LEGACY" {
		t.Errorf("legacy-keyed TeamID = %q", cfg.Workspaces["T02LEGACY"].TeamID)
	}
}

func TestLoadWorkspacesSlugKeyBadTeamID(t *testing.T) {
	// A slug-keyed block whose team_id field doesn't look like a
	// real Slack team ID should fail loudly rather than silently.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	data := []byte(`
[workspaces.work]
team_id = "not-a-real-id"
`)
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected error for slug-keyed block with malformed team_id")
	}
}

func TestWorkspaceByTeamID(t *testing.T) {
	c := Config{
		Workspaces: map[string]Workspace{
			"work":   {TeamID: "T01", Order: 1},
			"T02LEG": {TeamID: "T02LEG", Order: 2},
		},
	}
	if ws, ok := c.WorkspaceByTeamID("T01"); !ok || ws.Order != 1 {
		t.Errorf("WorkspaceByTeamID(T01) = %+v, %v", ws, ok)
	}
	if ws, ok := c.WorkspaceByTeamID("T02LEG"); !ok || ws.Order != 2 {
		t.Errorf("WorkspaceByTeamID(T02LEG) = %+v, %v", ws, ok)
	}
	if _, ok := c.WorkspaceByTeamID("nope"); ok {
		t.Error("expected WorkspaceByTeamID(nope) to be not found")
	}
}

func TestLoadWorkspaceOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	contents := `
[workspaces.work]
team_id = "T01ABCDEF"
order = 1

[workspaces.side]
team_id = "T02XYZABC"
order = 2

[workspaces.oss]
team_id = "T03QQQRRR"
`
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Workspaces["work"].Order; got != 1 {
		t.Errorf("work order = %d, want 1", got)
	}
	if got := cfg.Workspaces["side"].Order; got != 2 {
		t.Errorf("side order = %d, want 2", got)
	}
	if got := cfg.Workspaces["oss"].Order; got != 0 {
		t.Errorf("oss order (unset) = %d, want 0", got)
	}
}
