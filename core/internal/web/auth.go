package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// The administrator's password and the setup code live in files under
// <data>/web, so `vnvr-core web-reset` works while the server runs.
const (
	passwordFile  = "password.json"
	setupCodeFile = "setup-code"

	// MinPassword is the shortest administrator password.
	MinPassword = 10
	maxPassword = 256

	sessionIdle = 7 * 24 * time.Hour
	sessionMax  = 30 * 24 * time.Hour
	confirmFor  = time.Minute
	maxSessions = 64

	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 2
)

// Error texts are English keys the interface translates.
var (
	errWrongPassword = errors.New("Wrong password")
	errWrongCode     = errors.New("Wrong setup code")
	errWeakPassword  = errors.New("Use at least 10 characters")
	errLocked        = errors.New("Too many attempts. Wait a while and try again.")
	errSetupDone     = errors.New("The password is already set. Sign in.")
	errNoSetup       = errors.New("Set the password first")
)

type passwordRecord struct {
	Salt    []byte `json:"salt"`
	Hash    []byte `json:"hash"`
	Time    uint32 `json:"time"`
	Memory  uint32 `json:"memory"`
	Threads uint8  `json:"threads"`
}

type session struct {
	created, used time.Time
	password      string // which password this session signed in with
	confirmed     map[string]time.Time
}

type auth struct {
	dir string
	now func() time.Time
	// hashing bounds how many Argon2 runs (64 MiB each) happen at once.
	hashing chan struct{}

	mu       sync.Mutex
	sessions map[[32]byte]*session
	fails    map[string]*failures
	all      failures
	// known are the addresses that signed in since the server started.
	known map[string]bool
}

type failures struct {
	n     int
	until time.Time
	last  time.Time
}

func newAuth(dataDir string, now func() time.Time) (*auth, error) {
	a := &auth{dir: filepath.Join(dataDir, "web"), now: now, hashing: make(chan struct{}, 2),
		sessions: map[[32]byte]*session{}, fails: map[string]*failures{}, known: map[string]bool{}}
	return a, os.MkdirAll(a.dir, 0o700)
}

func (a *auth) record() (*passwordRecord, error) {
	b, err := os.ReadFile(filepath.Join(a.dir, passwordFile))
	if err != nil {
		return nil, err
	}
	var r passwordRecord
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if len(r.Salt) == 0 || len(r.Hash) == 0 || r.Time == 0 || r.Memory == 0 || r.Threads == 0 {
		return nil, errors.New("web: the password file is damaged; run vnvr-core web-reset")
	}
	return &r, nil
}

// needsSetup: no password yet. A file that cannot be read is not that: it must
// not reopen setup.
func (a *auth) needsSetup() bool {
	_, err := os.Stat(filepath.Join(a.dir, passwordFile))
	return errors.Is(err, fs.ErrNotExist)
}

// setupCode returns the code that setup asks for, making one if there is none.
func (a *auth) setupCode() (string, error) {
	p := filepath.Join(a.dir, setupCodeFile)
	if b, err := os.ReadFile(p); err == nil && len(normalizeCode(string(b))) == 12 {
		return strings.TrimSpace(string(b)), nil
	}
	const letters = "ABCDEFGHJKMNPQRSTVWXYZ23456789" // no look-alikes
	var code []byte
	b := make([]byte, 1)
	for len(code) < 14 {
		if len(code) == 4 || len(code) == 9 {
			code = append(code, '-')
			continue
		}
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		if int(b[0]) >= 256-256%len(letters) {
			continue
		}
		code = append(code, letters[int(b[0])%len(letters)])
	}
	return string(code), writePrivate(p, append(code, '\n'))
}

func normalizeCode(s string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "", "\n", "", "\r", "", "\t", "").Replace(s))
}

// source is what failures are counted against: an IPv4 address, or the /64 an
// IPv6 machine picks its addresses from.
func source(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is6() || a.Is4In6() {
		return ip
	}
	p, err := a.Prefix(64)
	if err != nil {
		return ip
	}
	return p.String()
}

// attempt refuses a locked-out caller; the returned function records the
// outcome. Callers are slowed per address. When many addresses guess at once
// the strangers are stopped together; an address that has signed in before is
// not, so a stranger cannot keep the owner out.
func (a *auth) attempt(ip string) (func(ok bool), error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	src := source(ip)
	stranger := !a.known[ip]
	if now.Sub(a.all.last) > 10*time.Minute {
		a.all.n = 0
	}
	// Before anything is stored, so a locked server's memory does not grow.
	if stranger && now.Before(a.all.until) {
		return nil, errLocked
	}
	if len(a.fails) > 1024 {
		for k, f := range a.fails {
			if now.Sub(f.last) > time.Hour {
				delete(a.fails, k)
			}
		}
	}
	f := a.fails[src]
	if f == nil {
		f = &failures{}
		a.fails[src] = f
	}
	if now.Sub(f.last) > time.Hour {
		f.n = 0
	}
	if now.Before(f.until) {
		return nil, errLocked
	}
	// Counted before the password is checked, so parallel requests cannot all
	// try before the first one is found wrong.
	f.n++
	f.last = now
	if stranger {
		a.all.n++
		a.all.last = now
		if a.all.n >= 50 {
			a.all.until = now.Add(5 * time.Minute)
		}
	}
	if f.n >= 5 {
		f.until = now.Add(min(30*time.Second<<min(f.n-5, 6), 15*time.Minute))
	}
	return func(ok bool) {
		if !ok {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		delete(a.fails, src)
		if len(a.known) < 256 {
			a.known[ip] = true
		}
		if stranger && a.all.n > 0 {
			a.all.n--
		}
	}, nil
}

func (a *auth) hash(password string, r *passwordRecord) []byte {
	a.hashing <- struct{}{}
	defer func() { <-a.hashing }()
	return argon2.IDKey([]byte(password), r.Salt, r.Time, r.Memory, r.Threads, 32)
}

// check verifies the password, counting the attempt against ip.
func (a *auth) check(ip, password string) (*passwordRecord, error) {
	r, err := a.record()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errNoSetup
	}
	if err != nil {
		return nil, err
	}
	done, err := a.attempt(ip)
	if err != nil {
		return nil, err
	}
	ok := len(password) <= maxPassword && subtle.ConstantTimeCompare(a.hash(password, r), r.Hash) == 1
	done(ok)
	if !ok {
		return nil, errWrongPassword
	}
	return r, nil
}

func (a *auth) save(password string) (*passwordRecord, error) {
	if utf8.RuneCountInString(password) < MinPassword || len(password) > maxPassword {
		return nil, errWeakPassword
	}
	r := &passwordRecord{Salt: make([]byte, 16), Time: argonTime, Memory: argonMemory, Threads: argonThreads}
	if _, err := rand.Read(r.Salt); err != nil {
		return nil, err
	}
	r.Hash = a.hash(password, r)
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return r, writePrivate(filepath.Join(a.dir, passwordFile), b)
}

// setup sets the first password, given the code from the server's log.
func (a *auth) setup(ip, code, password string) (*passwordRecord, error) {
	if !a.needsSetup() {
		return nil, errSetupDone
	}
	want, err := a.setupCode()
	if err != nil {
		return nil, err
	}
	done, err := a.attempt(ip)
	if err != nil {
		return nil, err
	}
	ok := subtle.ConstantTimeCompare([]byte(normalizeCode(code)), []byte(normalizeCode(want))) == 1
	done(ok)
	if !ok {
		return nil, errWrongCode
	}
	r, err := a.save(password)
	if err != nil {
		return nil, err
	}
	_ = os.Remove(filepath.Join(a.dir, setupCodeFile))
	return r, nil
}

// signIn starts a session and returns its secret token.
func (a *auth) signIn(r *passwordRecord) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b)
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for k, s := range a.sessions {
		if a.expired(s, now) {
			delete(a.sessions, k)
		}
	}
	if len(a.sessions) >= maxSessions {
		var oldest [32]byte
		var t time.Time
		for k, s := range a.sessions {
			if t.IsZero() || s.used.Before(t) {
				oldest, t = k, s.used
			}
		}
		delete(a.sessions, oldest)
	}
	a.sessions[sha256.Sum256([]byte(token))] = &session{created: now, used: now, password: string(r.Hash), confirmed: map[string]time.Time{}}
	return token, nil
}

func (a *auth) expired(s *session, now time.Time) bool {
	return now.Sub(s.used) > sessionIdle || now.Sub(s.created) > sessionMax
}

// valid reports whether token is a live session of the current password.
func (a *auth) valid(token string) bool {
	if token == "" {
		return false
	}
	r, err := a.record()
	if err != nil {
		return false
	}
	k := sha256.Sum256([]byte(token))
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[k]
	now := a.now()
	if s == nil || a.expired(s, now) || s.password != string(r.Hash) {
		delete(a.sessions, k)
		return false
	}
	s.used = now
	return true
}

func (a *auth) signOut(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, sha256.Sum256([]byte(token)))
}

// confirm allows the session one call of method within a minute.
func (a *auth) confirm(token, method string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s := a.sessions[sha256.Sum256([]byte(token))]; s != nil {
		s.confirmed[method] = a.now().Add(confirmFor)
	}
}

// use spends a confirmation.
func (a *auth) use(token, method string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.sessions[sha256.Sum256([]byte(token))]
	if s == nil {
		return false
	}
	until, ok := s.confirmed[method]
	delete(s.confirmed, method)
	return ok && a.now().Before(until)
}

// Reset forgets the administrator password and returns the new setup code.
// Signed-in browsers lose their session.
func Reset(dataDir string) (string, error) {
	a, err := newAuth(dataDir, time.Now)
	if err != nil {
		return "", err
	}
	for _, f := range []string{passwordFile, setupCodeFile} {
		if err := os.Remove(filepath.Join(a.dir, f)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	return a.setupCode()
}

func writePrivate(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
