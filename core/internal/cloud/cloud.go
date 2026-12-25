// Package cloud is what this installation says to api.vnvr.app:
// anonymous install statistics, only after the owner agreed, and the free
// licence a Hub needs to use TURN on VNVR Cloud.
//
// A build without APIURL (every build from source) sends nothing.
package cloud

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// APIURL is VNVR's API. Only official builds set it:
// -ldflags "-X github.com/vnvr-app/vnvr-desktop/core/internal/cloud.APIURL=https://api.vnvr.app".
var APIURL = ""

// file holds the install key and the owner's choice, under the data folder.
// Not the vault: the Windows uninstaller reads it outside the service.
const file = "install.json"

const (
	pingEvery  = 7 * 24 * time.Hour
	checkEvery = 6 * time.Hour
)

var b64 = base64.RawURLEncoding

type state struct {
	Seed []byte `json:"seed"`
	// Stats is nil until the owner chose.
	Stats     *bool     `json:"stats,omitempty"`
	Installed bool      `json:"installed,omitempty"`
	LastPing  time.Time `json:"lastPing,omitzero"`
}

// Options configures a Client.
type Options struct {
	DataDir string
	Version string
	Logger  *slog.Logger
	// APIURL overrides APIURL (tests); HTTP and Now default to the real ones.
	APIURL  string
	HTTP    *http.Client
	Now     func() time.Time
	Machine func() string // the OS machine id, "" when unknown
}

// Client is this installation.
type Client struct {
	o    Options
	log  *slog.Logger
	path string

	mu sync.Mutex
	st state
}

// Open loads the installation, creating its key the first time.
func Open(o Options) (*Client, error) {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.APIURL == "" {
		o.APIURL = APIURL
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 15 * time.Second}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Machine == nil {
		o.Machine = machineID
	}
	c := &Client{o: o, log: o.Logger.With("component", "cloud"), path: filepath.Join(o.DataDir, file)}
	b, err := os.ReadFile(c.path)
	switch {
	case err == nil:
		if json.Unmarshal(b, &c.st) == nil && len(c.st.Seed) == ed25519.SeedSize {
			return c, nil
		}
		c.log.Warn("install file is damaged; making a new one")
		c.st = state{}
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	c.st.Seed = make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(c.st.Seed); err != nil {
		return nil, err
	}
	return c, c.save()
}

// save writes the state; the caller holds mu (or is Open).
func (c *Client) save() error {
	b, err := json.Marshal(c.st)
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Available says whether this build talks to VNVR at all.
func (c *Client) Available() bool { return c.o.APIURL != "" }

func (c *Client) key() ed25519.PrivateKey { return ed25519.NewKeyFromSeed(c.st.Seed) }

func pub(k ed25519.PrivateKey) string { return b64.EncodeToString(k.Public().(ed25519.PublicKey)) }

// Stats is the owner's choice; asked is false until there is one.
func (c *Client) Stats() (enabled, asked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st.Stats != nil && *c.st.Stats, c.st.Stats != nil
}

// SetStats saves the owner's choice.
func (c *Client) SetStats(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Stats = &on
	return c.save()
}

// Run sends the install event and a weekly ping while statistics are on.
func (c *Client) Run(ctx context.Context) {
	if !c.Available() {
		return
	}
	// The first check is soon, so a choice made at first run counts quickly.
	wait := time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		if err := c.Report(ctx); err != nil {
			c.log.Debug("statistics not sent", "err", err)
		}
		wait = checkEvery
		if _, asked := c.Stats(); !asked {
			wait = time.Minute
		}
	}
}

// Report sends what is due: the install event once, then a ping a week.
func (c *Client) Report(ctx context.Context) error {
	c.mu.Lock()
	on := c.st.Stats != nil && *c.st.Stats
	installed, last := c.st.Installed, c.st.LastPing
	c.mu.Unlock()
	event := ""
	switch {
	case !on || !c.Available():
	case !installed:
		event = "install"
	case c.o.Now().Sub(last) >= pingEvery:
		event = "ping"
	}
	if event == "" {
		return nil
	}
	if err := c.send(ctx, event); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.st.Installed, c.st.LastPing = true, c.o.Now().UTC()
	return c.save()
}

// Uninstall tells VNVR this installation is being removed, if it had been
// counted and statistics are still on.
func (c *Client) Uninstall(ctx context.Context) error {
	c.mu.Lock()
	due := c.st.Stats != nil && *c.st.Stats && c.st.Installed
	c.mu.Unlock()
	if !due || !c.Available() {
		return nil
	}
	return c.send(ctx, "uninstall")
}

func (c *Client) send(ctx context.Context, event string) error {
	c.mu.Lock()
	k := c.key()
	c.mu.Unlock()
	ts := c.o.Now().Unix()
	machine := ""
	if id := c.o.Machine(); id != "" {
		// Only tells a reinstall apart from a new computer; the OS id itself
		// never leaves this machine.
		m := hmac.New(sha256.New, []byte("vnvr-machine-v1"))
		m.Write([]byte(id))
		machine = b64.EncodeToString(m.Sum(nil))
	}
	msg := strings.Join([]string{"vnvr-install-v1", event, strconv.FormatInt(ts, 10),
		c.o.Version, runtime.GOOS, runtime.GOARCH, machine}, "\n")
	return c.post(ctx, "/v1/installs", map[string]any{
		"pk": pub(k), "event": event, "ts": ts, "version": c.o.Version,
		"os": runtime.GOOS, "arch": runtime.GOARCH, "machine": machine,
		"sig": b64.EncodeToString(ed25519.Sign(k, []byte(msg))),
	}, nil)
}

// ErrLoginRequired is a Hub that no account has signed in to.
var ErrLoginRequired = errors.New("cloud: sign in to VNVR Cloud first")

// ErrUpgradeRequired is a version VNVR Cloud no longer serves.
var ErrUpgradeRequired = errors.New("cloud: this version of VNVR must be updated")

// signed is a request about hubKey, signed by it and by this installation.
func (c *Client) signed(hubKey ed25519.PrivateKey, kind string, extra ...string) map[string]any {
	c.mu.Lock()
	k := c.key()
	c.mu.Unlock()
	ts := c.o.Now().Unix()
	msg := []byte(strings.Join(append([]string{kind, pub(hubKey), pub(k), strconv.FormatInt(ts, 10)}, extra...), "\n"))
	return map[string]any{
		"pk": pub(hubKey), "installPk": pub(k), "ts": ts,
		"sig":        b64.EncodeToString(ed25519.Sign(hubKey, msg)),
		"installSig": b64.EncodeToString(ed25519.Sign(k, msg)),
	}
}

var errNoAPI = errors.New("cloud: this build has no VNVR API")

// FreeLicence returns the free VNVR Cloud licence of hubKey and the address
// of its account; ErrLoginRequired until someone signed in (LoginStart).
func (c *Client) FreeLicence(ctx context.Context, hubKey ed25519.PrivateKey) (licence, email string, err error) {
	if !c.Available() {
		return "", "", errNoAPI
	}
	var out struct {
		Licence string `json:"licence"`
		Email   string `json:"email"`
	}
	body := c.signed(hubKey, "vnvr-register-v1")
	body["version"] = c.o.Version
	err = c.post(ctx, "/v1/hubs/register", body, &out)
	if err == nil && out.Licence == "" {
		err = errors.New("cloud: no licence in the answer")
	}
	return out.Licence, out.Email, err
}

// Login is a sign-in waiting to be finished in a browser.
type Login struct {
	URL     string
	Code    string
	Expires time.Time
}

// LoginStart asks for a sign-in page for hubKey; name is the computer as the
// page shows it.
func (c *Client) LoginStart(ctx context.Context, hubKey ed25519.PrivateKey, name string) (Login, error) {
	if !c.Available() {
		return Login{}, errNoAPI
	}
	body := c.signed(hubKey, "vnvr-login-v1", name)
	body["name"] = name
	var out struct {
		URL     string `json:"url"`
		Code    string `json:"code"`
		Expires int64  `json:"expires"`
	}
	if err := c.post(ctx, "/v1/login/start", body, &out); err != nil {
		return Login{}, err
	}
	// The page is opened in the person's browser: only VNVR's own.
	if !signInPage(c.o.APIURL, out.URL) {
		return Login{}, errors.New("cloud: unexpected sign-in address")
	}
	return Login{URL: out.URL, Code: out.Code, Expires: time.Unix(out.Expires, 0).UTC()}, nil
}

// SignOut takes hubKey off its account; del removes the account too.
func (c *Client) SignOut(ctx context.Context, hubKey ed25519.PrivateKey, del bool) error {
	if !c.Available() {
		return errNoAPI
	}
	ts := c.o.Now().Unix()
	msg := []byte(strings.Join([]string{"vnvr-signout-v1", pub(hubKey), strconv.FormatInt(ts, 10), strconv.FormatBool(del)}, "\n"))
	return c.post(ctx, "/v1/hubs/signout", map[string]any{
		"pk": pub(hubKey), "ts": ts, "delete": del,
		"sig": b64.EncodeToString(ed25519.Sign(hubKey, msg)),
	}, nil)
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.o.APIURL, "/")+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "vnvr-core")
	res, err := c.o.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		var refused struct {
			Error string `json:"error"`
		}
		if res.StatusCode == http.StatusForbidden && json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&refused) == nil && refused.Error == "login_required" {
			return ErrLoginRequired
		}
		if res.StatusCode == http.StatusUpgradeRequired {
			return ErrUpgradeRequired
		}
		return fmt.Errorf("cloud: %s: HTTP %d", path, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 16<<10)).Decode(out)
}

// signInPage says raw is the sign-in page of the API at api: on the API
// itself, or for https://api.<domain> also on https://account.<domain>.
func signInPage(api, raw string) bool {
	api = strings.TrimSuffix(api, "/")
	if strings.HasPrefix(raw, api+"/login?") {
		return true
	}
	domain, ok := strings.CutPrefix(api, "https://api.")
	return ok && strings.HasPrefix(raw, "https://account."+domain+"/login?")
}
