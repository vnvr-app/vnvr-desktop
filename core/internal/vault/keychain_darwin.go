//go:build darwin && cgo

package vault

/*
#cgo LDFLAGS: -framework CoreFoundation -framework Security
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>

static CFMutableDictionaryRef kcQuery(const char *service, const char *account) {
	CFMutableDictionaryRef q = CFDictionaryCreateMutable(NULL, 0,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFStringRef s = CFStringCreateWithCString(NULL, service, kCFStringEncodingUTF8);
	CFStringRef a = CFStringCreateWithCString(NULL, account, kCFStringEncodingUTF8);
	CFDictionarySetValue(q, kSecClass, kSecClassGenericPassword);
	CFDictionarySetValue(q, kSecAttrService, s);
	CFDictionarySetValue(q, kSecAttrAccount, a);
	CFRelease(s);
	CFRelease(a);
	return q;
}

static OSStatus kcPut(const char *service, const char *account, const void *data, int len) {
	CFMutableDictionaryRef q = kcQuery(service, account);
	CFDataRef d = CFDataCreate(NULL, data, len);
	CFMutableDictionaryRef upd = CFDictionaryCreateMutable(NULL, 0,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
	CFDictionarySetValue(upd, kSecValueData, d);
	OSStatus st = SecItemUpdate(q, upd);
	if (st == errSecItemNotFound) {
		CFDictionarySetValue(q, kSecValueData, d);
		CFDictionarySetValue(q, kSecAttrAccessible, kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly);
		st = SecItemAdd(q, NULL);
	}
	CFRelease(upd);
	CFRelease(d);
	CFRelease(q);
	return st;
}

// kcGet returns the secret in *out (malloc'd; caller frees) and its length.
static OSStatus kcGet(const char *service, const char *account, void **out, int *len) {
	CFMutableDictionaryRef q = kcQuery(service, account);
	CFDictionarySetValue(q, kSecReturnData, kCFBooleanTrue);
	CFDictionarySetValue(q, kSecMatchLimit, kSecMatchLimitOne);
	CFTypeRef res = NULL;
	OSStatus st = SecItemCopyMatching(q, &res);
	CFRelease(q);
	if (st != errSecSuccess) return st;
	CFDataRef d = (CFDataRef)res;
	*len = (int)CFDataGetLength(d);
	*out = malloc(*len > 0 ? *len : 1);
	if (*len > 0) memcpy(*out, CFDataGetBytePtr(d), *len);
	CFRelease(res);
	return st;
}

static OSStatus kcDelete(const char *service, const char *account) {
	CFMutableDictionaryRef q = kcQuery(service, account);
	OSStatus st = SecItemDelete(q);
	CFRelease(q);
	return st;
}
*/
import "C"

import (
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"unsafe"
)

// Native reports which backend Open uses on this build.
const Native = "keychain"

// masterAccount names the one Keychain item Open uses: the key that seals
// the vault files.
const masterAccount = "vault-key"

// KeychainVault stores each secret as a generic password in the login
// Keychain of the user running vnvr-core: service = Options.Service,
// account = the secret's key. Items are "this device only" and are readable
// after the first unlock, so vnvr-core works while the screen is locked.
//
// Open no longer stores secrets this way: macOS can ask for the login
// password once per item, so a first launch could show several dialogs.
// It is kept to hold the single master key and to read secrets saved by
// earlier versions (MigratingVault).
type KeychainVault struct {
	service string
}

// NewKeychainVault returns a vault on the given Keychain service name.
func NewKeychainVault(service string) *KeychainVault {
	return &KeychainVault{service: service}
}

// openNative keeps secrets in a FileVault under Dir/sealed whose key is one
// generic password in the login Keychain, so the Keychain is read once per
// start, not once per secret. A program signed with the same Team ID that
// created the item reads it without a dialog. Secrets that earlier versions
// kept as separate Keychain items are moved over when first read.
func openNative(o Options) (Vault, error) {
	if o.Dir == "" {
		return nil, errors.New("vault: Options.Dir is required")
	}
	kc := NewKeychainVault(o.Service)
	key, err := kc.loadOrCreateKey(masterAccount)
	if err != nil {
		return nil, fmt.Errorf("vault key: %w", err)
	}
	fv, err := NewFileVault(filepath.Join(o.Dir, "sealed"), key)
	if err != nil {
		return nil, err
	}
	return NewMigratingVault(fv, kc), nil
}

// loadOrCreateKey reads a FileVault key from the Keychain, creating a random
// one the first time.
func (v *KeychainVault) loadOrCreateKey(account string) ([]byte, error) {
	b, err := v.Get(account)
	if err == nil {
		if len(b) != KeySize {
			return nil, fmt.Errorf("keychain item %s has an unexpected size", account)
		}
		return b, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	b = make([]byte, KeySize)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	if err := v.Put(account, b); err != nil {
		return nil, err
	}
	return b, nil
}

func kcErr(st C.OSStatus) error {
	if st == C.errSecItemNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("keychain: OSStatus %d", int(st))
}

func (v *KeychainVault) Put(key string, secret []byte) error {
	if err := checkKey(key); err != nil {
		return err
	}
	s, a := C.CString(v.service), C.CString(key)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	var p unsafe.Pointer
	if len(secret) > 0 {
		p = C.CBytes(secret)
		defer C.free(p)
	}
	if st := C.kcPut(s, a, p, C.int(len(secret))); st != C.errSecSuccess {
		return kcErr(st)
	}
	return nil
}

func (v *KeychainVault) Get(key string) ([]byte, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	s, a := C.CString(v.service), C.CString(key)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	var out unsafe.Pointer
	var n C.int
	if st := C.kcGet(s, a, &out, &n); st != C.errSecSuccess {
		return nil, kcErr(st)
	}
	defer C.free(out)
	return C.GoBytes(out, n), nil
}

func (v *KeychainVault) Delete(key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	s, a := C.CString(v.service), C.CString(key)
	defer C.free(unsafe.Pointer(s))
	defer C.free(unsafe.Pointer(a))
	if st := C.kcDelete(s, a); st != C.errSecSuccess && st != C.errSecItemNotFound {
		return kcErr(st)
	}
	return nil
}
