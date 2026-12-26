//go:build webui

package web

import (
	"embed"
	"io/fs"
)

// dist is the built interface (ui/dist), copied here by scripts/build-server.
//
//go:embed all:dist
var dist embed.FS

// Embedded is the interface built into this program.
func Embedded() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil
	}
	return sub
}
