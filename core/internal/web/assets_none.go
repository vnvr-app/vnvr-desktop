//go:build !webui

package web

import "io/fs"

// Embedded is nil: this build carries no interface (see --web-dir).
func Embedded() fs.FS { return nil }
