// Package config reads ~/.config/slk/config.toml: which workspace is
// the default, and the names and order of the others.
package config

import (
	"errors"
	"os"

	toml "github.com/pelletier/go-toml/v2"
)

// Config is what the commands read from the file. Every other key is
// ignored: a file written for the terminal client slk came from, with
// its themes and key bindings, still loads.
type Config struct {
	General    General              `toml:"general"`
	Workspaces map[string]Workspace `toml:"workspaces"`
}

type General struct {
	// DefaultWorkspace is the workspace used when a command names none.
	DefaultWorkspace string `toml:"default_workspace"`
}

// Workspace is one [workspaces.<key>] block. The key is a name the user
// picked, with TeamID set in the block, or, in older files, the Slack
// team ID itself, with TeamID left out (Load fills it in from the key).
type Workspace struct {
	TeamID string `toml:"team_id"`
	// Order is the workspace's position in lists. Positive values come
	// first, ascending; 0 or unset sorts after them, by key.
	Order int `toml:"order"`
}

// Load reads the file at path. A missing file is an empty Config.
func Load(path string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	resolved, err := resolveWorkspaceKeys(cfg.Workspaces)
	if err != nil {
		return cfg, err
	}
	cfg.Workspaces = resolved
	return cfg, nil
}

// WorkspaceByTeamID returns the configured Workspace for the given
// team ID, scanning c.Workspaces (which is keyed by either slug or
// legacy team ID). Returns false if no workspace matches.
func (c Config) WorkspaceByTeamID(teamID string) (Workspace, bool) {
	if teamID == "" {
		return Workspace{}, false
	}
	for _, ws := range c.Workspaces {
		if ws.TeamID == teamID {
			return ws, true
		}
	}
	return Workspace{}, false
}
