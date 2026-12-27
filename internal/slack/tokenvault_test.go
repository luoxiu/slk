package slackclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fakeVault struct {
	mu    sync.Mutex
	items map[string][]byte
	err   error // every call fails with it
}

func (v *fakeVault) get(name string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err != nil {
		return nil, v.err
	}
	if d, ok := v.items[name]; ok {
		return d, nil
	}
	return nil, errSecretNotFound
}

func (v *fakeVault) add(name string, d []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err == nil {
		v.items[name] = d
	}
	return v.err
}

func (v *fakeVault) delete(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err == nil {
		delete(v.items, name)
	}
	return v.err
}

var vaultTestToken = Token{AccessToken: "dummy-token", Cookie: "dummy-cookie", Domain: "acme", TeamID: "T1", TeamName: "Acme"}

func tokenFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "T1.json"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A token file from before the keychain is moved there by the first read,
// and leaves no credential behind.
func TestVaultMovesOldTokenFile(t *testing.T) {
	dir, v := t.TempDir(), &fakeVault{items: map[string][]byte{}}
	if err := (&TokenStore{dir: dir}).Save(vaultTestToken); err != nil {
		t.Fatal(err)
	}
	store := &TokenStore{dir: dir, readVault: v, writeVault: v}
	for range 2 { // the read that moves it, and one after
		got, err := store.List()
		if err != nil || len(got) != 1 || got[0] != vaultTestToken {
			t.Fatalf("List = %d tokens, %v; want the saved one", len(got), err)
		}
		if f := tokenFile(t, dir); strings.Contains(f, "dummy-") || !strings.Contains(f, "Acme") {
			t.Fatal("token file still has a credential, or lost the workspace name")
		}
	}
	if err := store.Delete("T1"); err != nil || len(v.items) != 0 {
		t.Fatalf("Delete left %d items, %v", len(v.items), err)
	}
}

// The file is the only copy until the keychain has it.
func TestVaultFailureKeepsOldTokenFile(t *testing.T) {
	dir, v := t.TempDir(), &fakeVault{err: errors.New("locked")}
	if err := (&TokenStore{dir: dir}).Save(vaultTestToken); err != nil {
		t.Fatal(err)
	}
	got, err := (&TokenStore{dir: dir, readVault: v, writeVault: v}).List()
	if err != nil || len(got) != 1 || got[0] != vaultTestToken {
		t.Fatalf("List = %d tokens, %v; want the one in the file", len(got), err)
	}
	if !strings.Contains(tokenFile(t, dir), "dummy-token") {
		t.Fatal("credentials gone from the file though the keychain never took them")
	}
}

// Locked is not signed out; gone is.
func TestVaultUnreadableIsAnError(t *testing.T) {
	dir, v := t.TempDir(), &fakeVault{items: map[string][]byte{}}
	store := &TokenStore{dir: dir, readVault: v, writeVault: v}
	if err := store.Save(vaultTestToken); err != nil {
		t.Fatal(err)
	}
	v.err = errors.New("locked")
	if _, err := store.List(); err == nil {
		t.Fatal("List with a locked keychain: want an error")
	}
	newer := vaultTestToken
	newer.AccessToken = "dummy-newer"
	if err := store.Save(newer); err == nil {
		t.Fatal("Save with a locked keychain: want an error")
	}
	v.err = nil
	if got, err := store.List(); err != nil || len(got) != 1 || got[0] != vaultTestToken {
		t.Fatalf("after a failed Save, List = %d tokens, %v; want the old one", len(got), err)
	}
	v.items = map[string][]byte{}
	if got, err := store.List(); err != nil || len(got) != 0 {
		t.Fatalf("List with the item gone = %d tokens, %v; want none", len(got), err)
	}
}

// Replacing a token never leaves a moment without one, and no old items.
func TestVaultReadDuringSave(t *testing.T) {
	dir, v := t.TempDir(), &fakeVault{items: map[string][]byte{}}
	store := &TokenStore{dir: dir, readVault: v, writeVault: v}
	if err := store.Save(vaultTestToken); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 200 && err == nil; i++ {
			tok := vaultTestToken
			tok.AccessToken = strings.Repeat("x", i+1)
			err = store.Save(tok)
		}
		done <- err
	}()
	for {
		select {
		case err := <-done:
			if err != nil || len(v.items) != 1 {
				t.Fatalf("%d items left, %v; want 1", len(v.items), err)
			}
			return
		default:
			if got, err := store.List(); err != nil || len(got) != 1 {
				t.Fatalf("List during a Save = %d tokens, %v", len(got), err)
			}
		}
	}
}
