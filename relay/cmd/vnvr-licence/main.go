// Command vnvr-licence makes VNVR Cloud licence keys (docs/reference/relay-licence.md). It is a development and operations tool: the private key never
// belongs in the repository or on the relay server.
//
//	vnvr-licence keygen -out licence.key        # writes licence.key (0600), prints the public key
//	vnvr-licence issue -key licence.key -hub abcdefghijklmnop -days 31 -turn-gb 100 -turn-sessions 8
//	vnvr-licence inspect <token>                # shows the claims (no signature check)
//	vnvr-licence verify -pub <public key> -hub <hub id> <token>
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/relay/internal/licence"
	"github.com/vnvr-app/vnvr-desktop/relay/internal/wire"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "vnvr-licence:", err)
		os.Exit(2)
	}
}

const usage = `usage:
  vnvr-licence keygen -out FILE
  vnvr-licence issue -key FILE -hub HUB_ID [-plan cloud] [-days 31] [-turn-gb 100] [-turn-sessions 8] [-id ID]
  vnvr-licence inspect TOKEN
  vnvr-licence verify -pub PUBLIC_KEY -hub HUB_ID TOKEN`

func run(args []string, out io.Writer, now time.Time) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
		path := fs.String("out", "", "private key file to create")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *path == "" {
			return errors.New("keygen: -out is required")
		}
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(*path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = f.WriteString(licence.EncodeKey(priv.Seed()) + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "private key: %s (keep it offline; never commit it)\nLICENCE_PUBLIC_KEY=%s\n", *path, licence.EncodeKey(pub))
		return nil
	case "issue":
		fs := flag.NewFlagSet("issue", flag.ContinueOnError)
		keyPath := fs.String("key", "", "private key file from keygen")
		hub := fs.String("hub", "", "hub id (16 characters, shown on the Hub page)")
		plan := fs.String("plan", wire.PlanCloud, "plan name")
		days := fs.Int("days", 31, "valid for this many days")
		gb := fs.Float64("turn-gb", 100, "monthly TURN cap in GB (10^9 bytes); 0 = unlimited")
		sessions := fs.Int("turn-sessions", 8, "TURN sessions at once; 0 = unlimited")
		id := fs.String("id", "", "licence id (default: random)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if !wire.ValidID(*hub) {
			return errors.New("issue: -hub must be a 16-character hub id")
		}
		if *days <= 0 || *gb < 0 || *sessions < 0 {
			return errors.New("issue: -days must be positive, caps zero or more")
		}
		key, err := readKey(*keyPath)
		if err != nil {
			return err
		}
		if *id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			*id = "lic_" + hex.EncodeToString(b)
		}
		tok, err := licence.Sign(key, licence.Claims{ID: *id, Hub: *hub, Plan: *plan,
			TURNBytes: int64(*gb * 1e9), TURNSessions: *sessions,
			IssuedAt: now.Unix(), Expires: now.Add(time.Duration(*days) * 24 * time.Hour).Unix()})
		if err != nil {
			return err
		}
		fmt.Fprintln(out, tok)
		return nil
	case "inspect":
		if len(args) != 2 {
			return errors.New(usage)
		}
		c, _, _, err := licence.Parse(args[1])
		if err != nil {
			return err
		}
		return printClaims(out, c)
	case "verify":
		fs := flag.NewFlagSet("verify", flag.ContinueOnError)
		pub := fs.String("pub", "", "public key(s), comma-separated")
		hub := fs.String("hub", "", "hub id")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(usage)
		}
		keys, err := licence.ParsePublicKeys(*pub)
		if err != nil || len(keys) == 0 {
			return errors.New("verify: -pub needs a public key")
		}
		c, err := licence.Verify(fs.Arg(0), keys, *hub, now)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, "ok")
		return printClaims(out, c)
	}
	return errors.New(usage)
}

func readKey(path string) (ed25519.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("issue: -key is required")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	keys, err := licence.ParsePublicKeys(strings.TrimSpace(string(b))) // same encoding: 32 bytes
	if err != nil || len(keys) != 1 {
		return nil, errors.New("issue: " + path + " is not a key file from keygen")
	}
	return ed25519.NewKeyFromSeed(keys[0]), nil
}

func printClaims(out io.Writer, c licence.Claims) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\nexpires: %s\n", b, time.Unix(c.Expires, 0).UTC().Format(time.RFC3339))
	return nil
}
