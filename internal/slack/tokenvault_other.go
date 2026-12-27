//go:build !darwin || !cgo

package slackclient

// systemVaults: no keychain here, so credentials stay in the token files.
func systemVaults() (read, write secretVault) { return nil, nil }

// SignedBuild reports whether this slk keeps credentials in the keychain.
func SignedBuild() bool { return false }

// lock: only a store with a vault has steps to keep apart.
func (s *TokenStore) lock() (unlock func(), err error) { return func() {}, nil }
