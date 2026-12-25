//go:build !darwin && !windows

package cloud

import (
	"os"
	"strings"
)

func machineID() string {
	b, err := os.ReadFile("/etc/machine-id")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
