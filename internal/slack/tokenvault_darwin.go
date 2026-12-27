//go:build darwin && cgo

package slackclient

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <pwd.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

// The file-based keychain API is deprecated, but the one that replaces it
// needs an entitlement backed by a provisioning profile, which a plain
// command-line binary cannot carry.

// slk_open opens the login keychain by path: the default keychain is a
// setting any program can point at a keychain of its own.
//
// It also turns dialogs off for this process: agent commands run unattended,
// where a dialog would hang the caller. slk's own items need none.
static OSStatus slk_open(SecKeychainRef *kc) {
	SecKeychainSetUserInteractionAllowed(false);
	struct passwd *pw = getpwuid(getuid());
	char path[1024];
	if (!pw || snprintf(path, sizeof path, "%s/Library/Keychains/login.keychain-db", pw->pw_dir) >= (int)sizeof path)
		return errSecNoSuchKeychain;
	return SecKeychainOpen(path, kc);
}

static OSStatus slk_get(const char *svc, const char *acct, void **out, UInt32 *n) {
	SecKeychainRef kc = NULL;
	OSStatus st = slk_open(&kc);
	if (st != errSecSuccess) return st;
	st = SecKeychainFindGenericPassword(kc, strlen(svc), svc, strlen(acct), acct, n, out, NULL);
	CFRelease(kc);
	return st;
}

static void slk_free(void *p, UInt32 n) {
	memset_s(p, n, 0, n);
	SecKeychainItemFreeContent(NULL, p);
}

static OSStatus slk_add(const char *svc, const char *acct, const void *p, UInt32 n) {
	SecKeychainRef kc = NULL;
	OSStatus st = slk_open(&kc);
	if (st != errSecSuccess) return st;
	st = SecKeychainAddGenericPassword(kc, strlen(svc), svc, strlen(acct), acct, n, p, NULL);
	CFRelease(kc);
	return st;
}

static OSStatus slk_delete(const char *svc, const char *acct) {
	SecKeychainRef kc = NULL;
	OSStatus st = slk_open(&kc);
	if (st != errSecSuccess) return st;
	SecKeychainItemRef item = NULL;
	st = SecKeychainFindGenericPassword(kc, strlen(svc), svc, strlen(acct), acct, NULL, NULL, &item);
	if (st == errSecSuccess) {
		st = SecKeychainItemDelete(item);
		CFRelease(item);
	}
	CFRelease(kc);
	return st;
}

// slk_signed: is this process signed with a Developer ID, and running with the
// hardened runtime (so no other program can load code into it and borrow its
// access)?
static int slk_signed(void) {
	SecCodeRef self = NULL;
	SecStaticCodeRef code = NULL;
	SecRequirementRef req = NULL;
	CFDictionaryRef info = NULL;
	int ok = 0;
	if (SecCodeCopySelf(kSecCSDefaultFlags, &self) == errSecSuccess &&
	    SecRequirementCreateWithString(CFSTR("anchor apple generic"
	        " and certificate 1[field.1.2.840.113635.100.6.2.6] exists"
	        " and certificate leaf[field.1.2.840.113635.100.6.1.13] exists"),
	        kSecCSDefaultFlags, &req) == errSecSuccess &&
	    SecCodeCheckValidity(self, kSecCSDefaultFlags, req) == errSecSuccess &&
	    SecCodeCopyStaticCode(self, kSecCSDefaultFlags, &code) == errSecSuccess &&
	    SecCodeCopySigningInformation(code, kSecCSSigningInformation, &info) == errSecSuccess) {
		CFNumberRef num = CFDictionaryGetValue(info, kSecCodeInfoFlags);
		int64_t flags = 0;
		if (num) CFNumberGetValue(num, kCFNumberSInt64Type, &flags);
		ok = (flags & kSecCodeSignatureRuntime) != 0;
	}
	if (info) CFRelease(info);
	if (req) CFRelease(req);
	if (code) CFRelease(code);
	if (self) CFRelease(self);
	return ok;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"unsafe"
)

// keychainService names slk's items.
const keychainService = "slk"

// keychainVault keeps secrets in the login keychain; the item name is its account.
type keychainVault struct{}

// SignedBuild reports whether this slk keeps credentials in the keychain.
var SignedBuild = sync.OnceValue(func() bool { return C.slk_signed() != 0 })

// systemVaults: any build tries to read what a file says is in the keychain,
// so an unsigned one reports why it cannot. Only a signed one writes there.
func systemVaults() (read, write secretVault) {
	if SignedBuild() {
		return keychainVault{}, keychainVault{}
	}
	return keychainVault{}, nil
}

// lock keeps two slk processes from changing the same token at once. The
// kernel drops it when the process ends.
func (s *TokenStore) lock() (unlock func(), err error) {
	f, err := os.OpenFile(filepath.Join(s.dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("locking tokens: %w", err)
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("locking tokens: %w", err)
	}
	return func() { f.Close() }, nil
}

func (keychainVault) get(name string) ([]byte, error) {
	svc, acct, free := keychainNames(name)
	defer free()
	var p unsafe.Pointer
	var n C.UInt32
	if st := C.slk_get(svc, acct, &p, &n); st != C.errSecSuccess {
		return nil, keychainError(st)
	}
	defer C.slk_free(p, n)
	return C.GoBytes(p, C.int(n)), nil
}

func (keychainVault) add(name string, secret []byte) error {
	svc, acct, free := keychainNames(name)
	defer free()
	p := C.CBytes(secret)
	defer C.free(p)
	if st := C.slk_add(svc, acct, p, C.UInt32(len(secret))); st != C.errSecSuccess {
		return keychainError(st)
	}
	return nil
}

func (keychainVault) delete(name string) error {
	svc, acct, free := keychainNames(name)
	defer free()
	if st := C.slk_delete(svc, acct); st != C.errSecSuccess && st != C.errSecItemNotFound {
		return keychainError(st)
	}
	return nil
}

func keychainNames(name string) (svc, acct *C.char, free func()) {
	svc, acct = C.CString(keychainService), C.CString(name)
	return svc, acct, func() {
		C.free(unsafe.Pointer(svc))
		C.free(unsafe.Pointer(acct))
	}
}

func keychainError(st C.OSStatus) error {
	switch st {
	case C.errSecItemNotFound:
		return errSecretNotFound
	case C.errSecInteractionNotAllowed:
		return errors.New("the login keychain is locked (over SSH it often is); unlock it with 'security unlock-keychain' and retry")
	case C.errSecAuthFailed:
		return errors.New("the keychain refused this slk; only a release build signed by the same developer can read them")
	}
	return fmt.Errorf("keychain error %d", int(st))
}
