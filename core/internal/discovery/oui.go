package discovery

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

// oui.tsv.gz maps a MAC prefix (6 hex digits, upper case) to a short maker
// name, one "PREFIX<TAB>Maker" per line: the whole IEEE MA-L registry
// (~40 000 prefixes, ~0.8 MB, 0.3 MB compressed). It stays compressed in the
// binary, desktop and mobile alike, and is unpacked on the first lookup.
// Rebuild with genoui (see genoui/main.go).
//
//go:embed oui.tsv.gz
var ouiGz []byte

var (
	ouiOnce sync.Once
	ouiMap  map[string]string
)

// ouiMaker returns the maker registered for mac's prefix, or "". A locally
// administered (randomised) MAC, as phones use, has no maker.
func ouiMaker(mac string) string {
	hex := strings.ToUpper(strings.NewReplacer(":", "", "-", "").Replace(mac))
	if len(hex) < 6 {
		return ""
	}
	if b := hex[1]; b == '2' || b == '6' || b == 'A' || b == 'E' {
		return ""
	}
	ouiOnce.Do(func() {
		ouiMap = map[string]string{}
		zr, err := gzip.NewReader(bytes.NewReader(ouiGz))
		if err != nil {
			return
		}
		b, err := io.ReadAll(zr)
		if err != nil {
			return
		}
		for _, line := range strings.Split(string(b), "\n") {
			if p, name, ok := strings.Cut(line, "\t"); ok && len(p) == 6 && !strings.HasPrefix(p, "#") {
				ouiMap[p] = strings.TrimSpace(name)
			}
		}
	})
	return ouiMap[hex[:6]]
}
