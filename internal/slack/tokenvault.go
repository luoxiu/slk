package slackclient

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Without a vault a token file is the whole token. With one, the token is an
// item in the vault, and the file keeps the names, blank credentials and the
// item it points to (Token.Vault). Listing workspaces and noticing that a
// token changed (the file's modification time) work the same either way.
//
// The vault is the macOS login keychain, and only for a slk signed with a
// Developer ID and the hardened runtime: the keychain lets an item be read by
// the program that made it, recognized by its signature. An unsigned build
// has no identity that survives a rebuild, so it keeps the file.
//
// Every save makes a new item, points the file at it, and only then deletes
// the old one. So a crash loses nothing, a reader finds the old token or the
// new one, and slk never writes a credential into an item that another
// program could have made (and could read).

// secretVault holds secrets under names picked by the caller.
type secretVault interface {
	// get returns errSecretNotFound when there is no such item.
	get(name string) ([]byte, error)
	add(name string, secret []byte) error
	delete(name string) error // no error when there is no such item
}

var errSecretNotFound = errors.New("no such item")

// vaultError: the token may well be in the vault, but cannot be read now
// (locked, or not by this build).
type vaultError struct {
	team string
	err  error
}

func (e *vaultError) Error() string {
	return fmt.Sprintf("reading credentials for %s from the macOS keychain: %v", e.team, e.err)
}

func (e *vaultError) Unwrap() error { return e.err }

// InKeychain reports whether the credentials of teamID are in the keychain
// rather than in the token file.
func (s *TokenStore) InKeychain(teamID string) bool {
	token, err := s.readFile(teamID)
	return err == nil && token.Vault != "" && token.AccessToken == ""
}

// saveToVault stores token in the vault. The caller holds the store's lock.
func (s *TokenStore) saveToVault(token Token) error {
	old := ""
	if file, err := s.readFile(token.TeamID); err == nil {
		old = file.Vault
	}
	if old != "" {
		if have, err := getToken(s.writeVault, old); err == nil && have == token {
			return nil
		}
	}
	data, err := json.Marshal(token)
	if err != nil {
		return fmt.Errorf("marshaling token: %w", err)
	}
	name := token.TeamID + "." + rand.Text()
	if err := s.writeVault.add(name, data); err != nil {
		return fmt.Errorf("saving credentials to the keychain: %w", err)
	}
	file := token
	file.AccessToken, file.Cookie, file.Vault = "", "", name
	have, err := getToken(s.writeVault, name)
	if err == nil && have != token {
		err = errors.New("read back something else")
	}
	if err == nil {
		err = s.writeFile(file)
	}
	if err != nil {
		_ = s.writeVault.delete(name)
		return fmt.Errorf("saving credentials to the keychain: %w", err)
	}
	if old != "" {
		_ = s.writeVault.delete(old) // left over, it is still readable only by slk
	}
	return nil
}

// moveToVault moves a token still in its file to the vault, unless another
// slk did so, or saved a newer one, in the meantime.
func (s *TokenStore) moveToVault(teamID string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	token, err := s.readFile(teamID)
	if err != nil || token.Vault != "" || token.AccessToken == "" || token.TeamID != teamID {
		return err
	}
	return s.saveToVault(token)
}

// resolve turns what the file of teamID says into a usable token.
func (s *TokenStore) resolve(teamID string, file Token) (Token, error) {
	if file.Vault == "" {
		if s.writeVault != nil {
			// Best effort: the file still works, and the next run tries again.
			_ = s.moveToVault(teamID)
		}
		return file, nil
	}
	if s.readVault == nil {
		return Token{}, &vaultError{file.TeamName, errors.New("this build of slk has no keychain support")}
	}
	for {
		token, err := getToken(s.readVault, file.Vault)
		if err == nil && token.TeamID != teamID {
			err = errors.New("the item is for another workspace")
		}
		if err == nil {
			return token, nil
		}
		if !errors.Is(err, errSecretNotFound) {
			return Token{}, &vaultError{file.TeamName, err}
		}
		// A save may have replaced the item since the file was read.
		now, err := s.readFile(teamID)
		if err != nil {
			return Token{}, err
		}
		if now.Vault == file.Vault {
			return Token{}, fmt.Errorf("credentials for %s are gone from the keychain", file.TeamName)
		}
		if file = now; file.Vault == "" {
			return file, nil
		}
	}
}

func getToken(v secretVault, name string) (Token, error) {
	data, err := v.get(name)
	if err != nil {
		return Token{}, err
	}
	var token Token
	if err := json.Unmarshal(data, &token); err != nil {
		return Token{}, errors.New("unreadable item") // never the content
	}
	return token, nil
}

func (s *TokenStore) readFile(teamID string) (Token, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, teamID+".json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Token{}, fmt.Errorf("token not found for team %s", teamID)
		}
		return Token{}, fmt.Errorf("reading token: %w", err)
	}
	var token Token
	if err := json.Unmarshal(data, &token); err != nil {
		return Token{}, fmt.Errorf("unmarshaling token: %w", err)
	}
	return token, nil
}

// writeFile replaces token's file in one step: a slk reading at the same time
// sees the old file or the new one, never half of it.
func (s *TokenStore) writeFile(token Token) error {
	data, err := json.MarshalIndent(token, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling token: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*") // 0600
	if err != nil {
		return fmt.Errorf("writing token: %w", err)
	}
	_, werr := tmp.Write(data)
	serr := tmp.Sync() // the old item is deleted next, so this must be on disk
	cerr := tmp.Close()
	err = errors.Join(werr, serr, cerr)
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(s.dir, token.TeamID+".json"))
	}
	if err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("writing token: %w", err)
	}
	return nil
}
