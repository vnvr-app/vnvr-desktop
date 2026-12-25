//go:build windows

package vault

import (
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Native reports which backend Open uses on this build.
const Native = "dpapi"

// DPAPIVault seals each secret with CryptProtectData and keeps the blob in a file.
//
// Scope: by default the blob is bound to the Windows account running vnvr-core.
// Installed as a service that is the virtual account NT SERVICE\vnvr-core, or LocalSystem if the service is installed that
// way; run in the foreground it is the logged-in user. Only that account on this
// machine can decrypt, so copying the vault directory elsewhere is useless.
// With MachineScope any process on the machine could decrypt; it exists for
// recovery tooling and is not used by vnvr-core.
type DPAPIVault struct {
	dir          string
	machineScope bool
	mu           sync.Mutex
}

// dpapiEntropy is mixed into every blob so other apps' DPAPI calls cannot
// open our blobs by accident.
const dpapiEntropy = "vnvr-core vault v1:"

// dpapiVersion prefixes the plaintext before sealing. It versions the format
// and keeps the input non-empty: CryptProtectData rejects an empty blob with
// ERROR_INVALID_PARAMETER, and an empty secret is valid for the Vault contract.
const dpapiVersion byte = 1

// NewDPAPIVault opens (creating if needed) a DPAPI vault directory.
func NewDPAPIVault(dir string, machineScope bool) (*DPAPIVault, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &DPAPIVault{dir: dir, machineScope: machineScope}, nil
}

func openNative(o Options) (Vault, error) {
	return NewDPAPIVault(filepath.Join(o.Dir, "secrets"), false)
}

func (v *DPAPIVault) path(key string) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	return filepath.Join(v.dir, hex.EncodeToString([]byte(key))+".dpapi"), nil
}

func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func takeBlob(b *windows.DataBlob) []byte {
	if b.Data == nil {
		return nil
	}
	out := make([]byte, b.Size)
	copy(out, unsafe.Slice(b.Data, b.Size))
	windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	return out
}

func (v *DPAPIVault) flags() uint32 {
	f := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	if v.machineScope {
		f |= windows.CRYPTPROTECT_LOCAL_MACHINE
	}
	return f
}

func (v *DPAPIVault) Put(key string, secret []byte) error {
	p, err := v.path(key)
	if err != nil {
		return err
	}
	var out windows.DataBlob
	entropy := []byte(dpapiEntropy + key)
	pt := append([]byte{dpapiVersion}, secret...)
	if err := windows.CryptProtectData(blob(pt), nil, blob(entropy), 0, nil, v.flags(), &out); err != nil {
		return err
	}
	sealed := takeBlob(&out)
	v.mu.Lock()
	defer v.mu.Unlock()
	return writeFileAtomic(p, sealed)
}

func (v *DPAPIVault) Get(key string) ([]byte, error) {
	p, err := v.path(key)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	sealed, err := os.ReadFile(p)
	v.mu.Unlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var out windows.DataBlob
	entropy := []byte(dpapiEntropy + key)
	if err := windows.CryptUnprotectData(blob(sealed), nil, blob(entropy), 0, nil, v.flags(), &out); err != nil {
		return nil, errors.New("vault: cannot decrypt secret (other account or tampered file)")
	}
	pt := takeBlob(&out)
	if len(pt) == 0 || pt[0] != dpapiVersion {
		return nil, errors.New("vault: unknown secret format")
	}
	return pt[1:], nil
}

func (v *DPAPIVault) Delete(key string) error {
	p, err := v.path(key)
	if err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
