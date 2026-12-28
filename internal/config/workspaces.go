package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// teamIDKeyRe matches the shape of a raw Slack team ID
// (workspace IDs start with T, enterprise IDs with E). Used to
// recognize legacy [workspaces.T01ABCDEF] blocks that predate
// slug-keyed entries with explicit team_id fields.
var teamIDKeyRe = regexp.MustCompile(`^[TE][A-Z0-9]{6,}$`)

// isTeamIDKey reports whether s looks like a raw Slack team or
// enterprise ID. Used by Load to decide whether a [workspaces.<key>]
// TOML key whose block has no team_id field should be treated as a
// legacy team-ID key.
func isTeamIDKey(s string) bool {
	return teamIDKeyRe.MatchString(s)
}

// Slugify produces a lowercase, hyphen-separated slug from a
// human-readable name. Non-alphanumeric runes become hyphens; runs
// of hyphens are collapsed; leading/trailing hyphens are trimmed.
// Returns an empty string if the input has no alphanumeric content.
func Slugify(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevDash := true // suppress leading hyphens
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		default:
			if !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}

// resolveWorkspaceKeys fills in the TeamID of blocks keyed by team ID and
// checks the rest: a named block needs a team_id that looks like one, and
// no two names may share it.
//
// A block keyed by team ID next to a named one for the same team is
// dropped in favor of the name. The terminal client kept its own state in
// such a block, so files with both exist.
func resolveWorkspaceKeys(ws map[string]Workspace) (map[string]Workspace, error) {
	keys := make([]string, 0, len(ws))
	for key := range ws {
		keys = append(keys, key)
	}
	// Names before team IDs, so a name is what a team's first block is.
	sort.Slice(keys, func(i, j int) bool {
		a, b := isTeamIDKey(keys[i]), isTeamIDKey(keys[j])
		if a != b {
			return b
		}
		return keys[i] < keys[j]
	})
	out := make(map[string]Workspace, len(ws))
	keyByTeam := make(map[string]string, len(ws))
	for _, key := range keys {
		w := ws[key]
		if w.TeamID == "" {
			if !isTeamIDKey(key) {
				return nil, fmt.Errorf("workspace %q is missing team_id", key)
			}
			w.TeamID = key
		}
		if !isTeamIDKey(w.TeamID) {
			return nil, fmt.Errorf("workspace %q: team_id %q does not look like a Slack team ID", key, w.TeamID)
		}
		if first, dup := keyByTeam[w.TeamID]; dup {
			if key == w.TeamID {
				continue
			}
			return nil, fmt.Errorf("workspaces %q and %q both reference team_id %q", first, key, w.TeamID)
		}
		keyByTeam[w.TeamID] = key
		out[key] = w
	}
	return out, nil
}
