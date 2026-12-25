//go:build !darwin && !freebsd && !netbsd && !openbsd && !dragonfly && !linux && !windows

package discovery

import "errors"

func arpTable() (map[string]string, error) {
	return nil, errors.New("no neighbour table on this system")
}
