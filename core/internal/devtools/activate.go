package devtools

// Activation of factory-new devices: a new
// Hikvision or Dahua unit has no account until it is given an admin
// password over the LAN. Only the schemes shown working on real devices by
// public code are used; anything else is ErrActivateUnsupported, and the
// user is pointed to the vendor's tool.
//
// Hikvision (ISAPI, no auth): POST /ISAPI/Security/challenge with our RSA
// public key, as base64 of the modulus in lower-case hex; the device answers
// a random hex string encrypted to that key (PKCS#1 v1.5); its last 32 hex
// characters are the AES-128 key. PUT /ISAPI/System/activate with the first
// 16 of those characters plus the zero-padded password, AES-128-ECB, as
// base64 of lower-case hex. Passwords are 8 to 16 ASCII characters.
// Sources: github.com/qb60/hikvision-configure, nepeat activate_camera.py,
// jesbinjoseph/terraform-provider-hikvision (internal/isapi/activate.go).
//
// Dahua (DHIP UDP 37810, no auth): Security.getEncryptInfo returns the
// device's RSA key "N:<hex>,E:<hex>" and the ciphers it takes; DevInit.account
// sends {"name":"admin","pwd":…} encrypted with a random 32-character key,
// AES-256-CBC with the IV "0000000000000000" (cipher "RPAC-256"), the key
// encrypted to the device (PKCS#1 v1.5, upper-case hex "salt"). Only
// RPAC-256 is used: it is the one shown working on a camera
// (github.com/rooterkyberian/dahua-tools dahua_init.py; mcw0/DahuaConsole
// for the DHIP framing).

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/discovery"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers/httpauth"
	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

var (
	// ErrActivateUnsupported: this device or firmware wants an activation
	// scheme VNVR does not speak yet; use the vendor's tool.
	ErrActivateUnsupported = errors.New("devtools: activation scheme not supported")
	// ErrAlreadyActive: the device already has a password.
	ErrAlreadyActive = errors.New("devtools: device is already activated")
)

// ActivateSpec names a factory-new device and the admin password to give it.
type ActivateSpec struct {
	Vendor   model.Vendor
	Host     string
	Port     int // HTTP port (Hikvision); 0 = 80
	HTTPS    bool
	MAC      string // required for Dahua
	Password string
	// Client is used for Hikvision requests (tests, proxies); nil = default.
	Client *http.Client
	// DHIP sends a Dahua request and returns the matching reply; nil =
	// discovery.DHIPCall. Tests replace it.
	DHIP func(ctx context.Context, host, mac string, body []byte, match func([]byte) bool) ([]byte, error)
}

// ActivateUser is the account a Dahua unit is set up with; Hikvision always
// names it admin.
const ActivateUser = "admin"

// ActivationProblem returns an English key for a password that cannot be
// used to activate a device of vendor, or "".
func ActivationProblem(vendor model.Vendor, pw string) string {
	if p := PasswordProblem(pw, ActivateUser); p != "" {
		return p
	}
	if vendor == model.VendorHikvision && len(pw) > 16 {
		return "Hikvision devices take 8 to 16 characters."
	}
	return ""
}

// Activate gives a factory-new device its admin password. On success the
// device can be logged in to as ActivateUser with spec.Password.
func Activate(ctx context.Context, spec ActivateSpec) error {
	if p := ActivationProblem(spec.Vendor, spec.Password); p != "" {
		return invalid(p)
	}
	switch spec.Vendor {
	case model.VendorHikvision:
		return activateHikvision(ctx, spec)
	case model.VendorDahua:
		return activateDahua(ctx, spec)
	}
	return ErrActivateUnsupported
}

// --- Hikvision ---

func activateHikvision(ctx context.Context, s ActivateSpec) error {
	t := drivers.Target{Host: s.Host, Port: s.Port, HTTPS: s.HTTPS, Client: s.Client}
	c := httpauth.Client(t)
	base := httpauth.BaseURL(t, 80)

	if active, ok := hikActivated(ctx, c, base); ok && active {
		return ErrAlreadyActive
	}
	key, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		return err
	}
	pub := base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("%0256x", key.N)))
	r, err := hikDo(ctx, c, http.MethodPost, base+"/ISAPI/Security/challenge",
		`<?xml version="1.0" encoding="UTF-8"?><PublicKey><key>`+pub+`</key></PublicKey>`)
	if err != nil {
		return err
	}
	var ch struct {
		Key string `xml:"key"`
	}
	if r.Status/100 != 2 || xml.Unmarshal(r.Body, &ch) != nil || ch.Key == "" {
		return hikErr(r)
	}
	random, err := hikRandom(key, ch.Key)
	if err != nil {
		return ErrActivateUnsupported
	}
	aesKey, _ := hex.DecodeString(random[len(random)-32:])
	plain := append([]byte(random[len(random)-32:][:16]), zeroPad([]byte(s.Password))...)
	ct, err := ecbEncrypt(aesKey, plain)
	if err != nil {
		return err
	}
	pw := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(ct)))
	r, err = hikDo(ctx, c, http.MethodPut, base+"/ISAPI/System/activate",
		`<?xml version="1.0" encoding="UTF-8"?><ActivateInfo><password>`+pw+`</password></ActivateInfo>`)
	if err != nil {
		return err
	}
	if r.Status/100 != 2 {
		return hikErr(r)
	}
	return nil
}

// hikRandom decrypts the challenge answer: base64 of hex of the RSA
// ciphertext, holding at least 32 hex characters.
func hikRandom(key *rsa.PrivateKey, b64 string) (string, error) {
	hx, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", err
	}
	ct, err := hex.DecodeString(strings.TrimSpace(string(hx)))
	if err != nil {
		return "", err
	}
	pt, err := rsa.DecryptPKCS1v15(nil, key, ct)
	if err != nil {
		return "", err
	}
	s := string(pt)
	if len(s) < 32 {
		return "", errors.New("short challenge")
	}
	if _, err := hex.DecodeString(s[len(s)-32:]); err != nil {
		return "", err
	}
	return s, nil
}

// hikActivated reads /SDK/activateStatus; ok is false when the device does
// not say.
func hikActivated(ctx context.Context, c *http.Client, base string) (active, ok bool) {
	r, err := hikDo(ctx, c, http.MethodGet, base+"/SDK/activateStatus", "")
	if err != nil || r.Status/100 != 2 {
		return false, false
	}
	var st struct {
		Activated string `xml:"Activated"`
	}
	if xml.Unmarshal(r.Body, &st) != nil || st.Activated == "" {
		return false, false
	}
	return strings.EqualFold(strings.TrimSpace(st.Activated), "true"), true
}

func hikDo(ctx context.Context, c *http.Client, method, url, body string) (*httpauth.Response, error) {
	var rd *strings.Reader
	if body != "" {
		rd = strings.NewReader(body)
	} else {
		rd = strings.NewReader("")
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return nil, err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/xml")
	}
	return httpauth.Do(c, req)
}

func hikErr(r *httpauth.Response) error {
	var rs struct {
		SubStatusCode string `xml:"subStatusCode"`
	}
	_ = xml.Unmarshal(r.Body, &rs)
	switch {
	case r.Status == http.StatusNotFound || r.Status == http.StatusNotImplemented:
		return ErrActivateUnsupported
	case strings.EqualFold(rs.SubStatusCode, "activated") || strings.Contains(strings.ToLower(rs.SubStatusCode), "alreadyactiv"):
		return ErrAlreadyActive
	case r.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(rs.SubStatusCode), "password"):
		return invalid("The device did not accept this password. Try a longer one with letters, digits and a symbol.")
	case r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
		return ErrAlreadyActive // only an activated unit asks for a login
	}
	return fmt.Errorf("hikvision: activation answered HTTP %d %s", r.Status, rs.SubStatusCode)
}

// --- Dahua ---

func activateDahua(ctx context.Context, s ActivateSpec) error {
	call := s.DHIP
	if call == nil {
		call = discovery.DHIPCall
	}
	if s.MAC == "" {
		return invalid("Scan again: VNVR needs the device's MAC address to activate it.")
	}
	mac := strings.ToLower(s.MAC)
	step := func(method string, params any, id int, want func(dhipReply) bool) (dhipReply, error) {
		body, _ := json.Marshal(map[string]any{"method": method, "params": params, "mac": mac, "id": id})
		cctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		var got dhipReply
		_, err := call(cctx, s.Host, mac, body, func(b []byte) bool {
			var r dhipReply
			if json.Unmarshal(b, &r) != nil || !want(r) {
				return false
			}
			got = r
			return true
		})
		if errors.Is(err, discovery.ErrNoReply) {
			return got, drivers.ErrUnreachable
		}
		return got, err
	}

	info, err := step("Security.getEncryptInfo", map[string]any{"mac": mac, "uni": 1}, 1,
		func(r dhipReply) bool { return r.Params.Pub != "" })
	if err != nil {
		return err
	}
	if !slicesContainsFold(info.Params.Cipher, "RPAC-256") && !slicesContainsFold(info.Params.Cipher, "RPAC") {
		return ErrActivateUnsupported
	}
	pub, err := dahuaKey(info.Params.Pub)
	if err != nil {
		return ErrActivateUnsupported
	}
	key := randomAlnum(32)
	plain, _ := json.Marshal(map[string]string{"name": ActivateUser, "pwd": s.Password})
	ct, err := cbcEncrypt([]byte(key), []byte("0000000000000000"), zeroPad(append(plain, '\n')))
	if err != nil {
		return err
	}
	salt, err := rsa.EncryptPKCS1v15(rand.Reader, pub, []byte(key))
	if err != nil {
		return err
	}
	res, err := step("DevInit.account", map[string]any{
		"uni":     1,
		"salt":    strings.ToUpper(hex.EncodeToString(salt)),
		"cipher":  "RPAC-256",
		"content": base64.StdEncoding.EncodeToString(ct),
	}, 2, func(r dhipReply) bool { return r.Params.Result != nil })
	if err != nil {
		return err
	}
	if !*res.Params.Result {
		if res.Error.Code != 0 && strings.Contains(strings.ToLower(res.Error.Message), "init") {
			return ErrAlreadyActive
		}
		return fmt.Errorf("dahua: setup refused (%d %s)", res.Error.Code, res.Error.Message)
	}
	return nil
}

type dhipReply struct {
	Method string `json:"method"`
	Params struct {
		Pub    string   `json:"pub"`
		Cipher []string `json:"cipher"`
		Result *bool    `json:"result"`
	} `json:"params"`
	Error struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// dahuaKey parses "N:<hex>,E:<hex>".
func dahuaKey(s string) (*rsa.PublicKey, error) {
	var n, e string
	for _, part := range strings.Split(s, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), ":")
		switch strings.ToUpper(k) {
		case "N":
			n = v
		case "E":
			e = v
		}
	}
	N, ok1 := new(big.Int).SetString(n, 16)
	E, ok2 := new(big.Int).SetString(e, 16)
	if !ok1 || !ok2 || N.BitLen() < 512 || !E.IsInt64() || E.Int64() < 3 {
		return nil, errors.New("bad key")
	}
	return &rsa.PublicKey{N: N, E: int(E.Int64())}, nil
}

// --- helpers ---

func zeroPad(b []byte) []byte {
	if r := len(b) % aes.BlockSize; r != 0 || len(b) == 0 {
		b = append(b, make([]byte, aes.BlockSize-r)...)
	}
	return b
}

func ecbEncrypt(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(plain))
	for i := 0; i < len(plain); i += aes.BlockSize {
		blk.Encrypt(out[i:], plain[i:i+aes.BlockSize])
	}
	return out, nil
}

func cbcEncrypt(key, iv, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(blk, iv).CryptBlocks(out, plain)
	return out, nil
}

func randomAlnum(n int) string {
	const set = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = set[int(b[i])%len(set)]
	}
	return string(b)
}

func slicesContainsFold(l []string, v string) bool {
	for _, s := range l {
		if strings.EqualFold(strings.TrimSpace(s), v) {
			return true
		}
	}
	return false
}
