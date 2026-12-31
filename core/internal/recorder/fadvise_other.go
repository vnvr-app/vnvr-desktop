//go:build !linux

package recorder

import "os"

func dropPageCache(*os.File) {}
