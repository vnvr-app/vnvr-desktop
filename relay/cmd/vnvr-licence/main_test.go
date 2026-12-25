package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKeygenIssueVerify(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "licence.key")
	now := time.Unix(1_800_000_000, 0)
	var out bytes.Buffer
	if err := run([]string{"keygen", "-out", key}, &out, now); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal("key file mode", err)
	}
	if err := run([]string{"keygen", "-out", key}, &out, now); err == nil {
		t.Fatal("keygen overwrote a key")
	}
	pub := ""
	for _, l := range strings.Split(out.String(), "\n") {
		if v, ok := strings.CutPrefix(l, "LICENCE_PUBLIC_KEY="); ok {
			pub = v
		}
	}
	out.Reset()
	if err := run([]string{"issue", "-key", key, "-hub", "abcdefghijklmnop", "-days", "30", "-turn-gb", "50", "-turn-sessions", "6", "-id", "lic_t"}, &out, now); err != nil {
		t.Fatal(err)
	}
	tok := strings.TrimSpace(out.String())
	out.Reset()
	if err := run([]string{"verify", "-pub", pub, "-hub", "abcdefghijklmnop", tok}, &out, now); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"turnBytes": 50000000000`) || !strings.Contains(out.String(), `"turnSessions": 6`) {
		t.Fatal(out.String())
	}
	if err := run([]string{"verify", "-pub", pub, "-hub", "bbbbbbbbbbbbbbbb", tok}, &out, now); err == nil {
		t.Fatal("wrong hub verified")
	}
	if err := run([]string{"verify", "-pub", pub, "-hub", "abcdefghijklmnop", tok}, &out, now.Add(31*24*time.Hour)); err == nil {
		t.Fatal("expired verified")
	}
	if err := run([]string{"inspect", tok}, &out, now); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"issue", "-key", key, "-hub", "nope"}, &out, now); err == nil {
		t.Fatal("bad hub id accepted")
	}
}
