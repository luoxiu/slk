// Package slackclient wraps the slack-go library with token management,
// Socket Mode event handling, and a simplified Web API interface.
package slackclient

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Token holds browser session credentials for a single Slack workspace.
type Token struct {
	AccessToken string `json:"access_token"` // xoxc-... token
	Cookie      string `json:"cookie"`       // d cookie value
	Domain      string `json:"domain"`       // workspace subdomain (to re-mint)
	TeamID      string `json:"team_id"`
	TeamName    string `json:"team_name"`
	// Source is TokenSourceBrowser for a token signed in from a browser
	// session, empty for one read from the Slack desktop app.
	Source string `json:"source,omitempty"`
	// Vault names the keychain item a token file's credentials are in, when
	// they are not in the file (see tokenvault.go). Empty in every Token the
	// store returns.
	Vault string `json:"vault,omitempty"`
}

// TokenSourceBrowser marks a token the user signed in from a browser session
// (slk --add-workspace --browser). Startup re-minting leaves it alone: the
// desktop app may be signed in to the same workspace as someone else.
const TokenSourceBrowser = "browser"

// TokenStore persists Slack tokens as JSON files in a directory,
// one file per workspace ({teamID}.json). A signed macOS build keeps the
// credentials in the keychain instead (see tokenvault.go).
type TokenStore struct {
	dir                   string
	readVault, writeVault secretVault // nil: none
}

// NewTokenStore creates a TokenStore that reads/writes to the given directory.
func NewTokenStore(dir string) *TokenStore {
	read, write := systemVaults()
	return &TokenStore{dir: dir, readVault: read, writeVault: write}
}

// Save writes a token to disk, creating the directory if needed.
// File permissions are restricted to owner-only (0600).
func (s *TokenStore) Save(token Token) error {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return fmt.Errorf("creating token dir: %w", err)
	}
	token.Vault = ""
	if s.writeVault == nil {
		old, _ := s.readFile(token.TeamID)
		if err := s.writeFile(token); err != nil {
			return err
		}
		if old.Vault != "" && s.readVault != nil {
			_ = s.readVault.delete(old.Vault) // a signed slk's item, now replaced
		}
		return nil
	}
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return s.saveToVault(token)
}

// Load reads a token for the given team ID from disk.
// Returns an error if the token file does not exist.
func (s *TokenStore) Load(teamID string) (Token, error) {
	token, err := s.readFile(teamID)
	if err != nil {
		return Token{}, err
	}
	return s.resolve(teamID, token)
}

// List returns all tokens stored on disk.
// Corrupted token files, and ones whose credentials are gone from the
// keychain, are silently skipped. A keychain that cannot be read is an error:
// skipping would look like being signed out.
func (s *TokenStore) List() ([]Token, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("listing tokens: %w", err)
	}

	var tokens []Token
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		teamID := strings.TrimSuffix(entry.Name(), ".json")
		token, err := s.Load(teamID)
		if errors.As(err, new(*vaultError)) {
			return nil, err
		}
		if err != nil {
			continue // skip corrupted tokens
		}
		tokens = append(tokens, token)
	}
	return tokens, nil
}

// Delete removes a token file for the given team ID.
// Returns nil if the file does not exist.
func (s *TokenStore) Delete(teamID string) error {
	item := ""
	if s.readVault != nil {
		if _, err := os.Stat(s.dir); err == nil {
			unlock, err := s.lock()
			if err != nil {
				return err
			}
			defer unlock()
		}
		if file, err := s.readFile(teamID); err == nil {
			item = file.Vault
		}
	}
	if item != "" {
		if err := s.readVault.delete(item); err != nil {
			return fmt.Errorf("deleting credentials from the keychain: %w", err)
		}
	}
	path := filepath.Join(s.dir, teamID+".json")
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("deleting token: %w", err)
	}
	return nil
}
