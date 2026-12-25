//go:build !windows && !(darwin && cgo)

package vault

func openNative(o Options) (Vault, error) {
	return OpenFileVault(o)
}

// Native reports which backend Open uses on this build.
const Native = "file"
