package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// The installer's site book and its key travel together.
func TestRestoreSiteBook(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name            string
		bookInBackup    bool
		wantBook, wantK string
	}{
		{"with a book", true, "book then", "key then"},
		// A key made before anything was saved must not orphan today's book.
		{"key without a book", false, "book now", "key now"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			site := filepath.Join(e.data, "site")
			book := filepath.Join(e.data, filepath.FromSlash(SiteFile))
			os.MkdirAll(site, 0o700)
			e.svc.Source.SiteDir = site
			e.svc.Source.Secrets = func(context.Context) (map[string][]byte, error) {
				k, err := e.v.Get(SiteVaultKey)
				if err != nil {
					return nil, err
				}
				return map[string][]byte{SiteVaultKey: k}, nil
			}
			e.v.Put(SiteVaultKey, []byte("key then"))
			if tc.bookInBackup {
				os.WriteFile(book, []byte("book then"), 0o600)
			}
			res, err := Run(ctx, e.svc.Source, Options{Folder: e.drive, Passphrase: "a passphrase", WorkFactor: 10}, e.now)
			if err != nil {
				t.Fatal(err)
			}

			e.v.Put(SiteVaultKey, []byte("key now"))
			os.WriteFile(book, []byte("book now"), 0o600)
			os.WriteFile(book+".bak", []byte("book before"), 0o600)
			if _, err := e.svc.Stage(ctx, res.Path, "a passphrase", res.Manifest.Schema); err != nil {
				t.Fatal(err)
			}
			e.st.Close()
			a := ApplyPending(e.data, "core.db", e.events, e.v, e.now)
			if a == nil || a.Error != "" {
				t.Fatalf("applied: %+v", a)
			}
			if got, _ := os.ReadFile(book); string(got) != tc.wantBook {
				t.Errorf("book %q", got)
			}
			if got, _ := e.v.Get(SiteVaultKey); string(got) != tc.wantK {
				t.Errorf("key %q", got)
			}
			if tc.bookInBackup {
				if _, err := os.Stat(book + ".bak"); err == nil {
					t.Error("kept a copy the key cannot read")
				}
				if got, _ := os.ReadFile(filepath.Join(a.Previous, "installer.vnvr")); string(got) != "book now" {
					t.Errorf("previous book %q", got)
				}
			}
		})
	}
}
