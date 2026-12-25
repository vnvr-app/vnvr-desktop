package devtools

import (
	"bytes"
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
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/vnvr-app/vnvr-desktop/core/internal/model"
)

// fakeHik plays a factory-new Hikvision unit, decrypting exactly as the
// scheme in activate.go describes.
type fakeHik struct {
	active   bool
	random   string // 32 hex chars, the AES key in hex
	password string
}

func (f *fakeHik) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/SDK/activateStatus":
		fmt.Fprintf(w, "<ActivateStatus><Activated>%v</Activated></ActivateStatus>", f.active)
	case r.Method == http.MethodPost && r.URL.Path == "/ISAPI/Security/challenge":
		var pk struct {
			Key string `xml:"key"`
		}
		_ = xml.Unmarshal(body, &pk)
		hx, _ := base64.StdEncoding.DecodeString(pk.Key)
		n, ok := new(big.Int).SetString(string(hx), 16)
		if !ok || len(hx) != 256 {
			w.WriteHeader(400)
			return
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		f.random = hex.EncodeToString(b)
		ct, _ := rsa.EncryptPKCS1v15(rand.Reader, &rsa.PublicKey{N: n, E: 65537}, []byte(f.random))
		fmt.Fprintf(w, `<Challenge version="2.0"><key>%s</key></Challenge>`,
			base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(ct))))
	case r.Method == http.MethodPut && r.URL.Path == "/ISAPI/System/activate":
		if f.active {
			w.WriteHeader(403)
			fmt.Fprint(w, "<ResponseStatus><subStatusCode>activated</subStatusCode></ResponseStatus>")
			return
		}
		var ai struct {
			Password string `xml:"password"`
		}
		_ = xml.Unmarshal(body, &ai)
		hx, _ := base64.StdEncoding.DecodeString(ai.Password)
		ct, _ := hex.DecodeString(string(hx))
		key, _ := hex.DecodeString(f.random)
		blk, _ := aes.NewCipher(key)
		pt := make([]byte, len(ct))
		for i := 0; i+16 <= len(ct); i += 16 {
			blk.Decrypt(pt[i:], ct[i:i+16])
		}
		if len(pt) < 32 || string(pt[:16]) != f.random[:16] {
			w.WriteHeader(400)
			fmt.Fprint(w, "<ResponseStatus><subStatusCode>badParameters</subStatusCode></ResponseStatus>")
			return
		}
		f.password = string(bytes.TrimRight(pt[16:], "\x00"))
		f.active = true
		fmt.Fprint(w, "<ResponseStatus><statusCode>1</statusCode></ResponseStatus>")
	default:
		w.WriteHeader(404)
	}
}

func hikSpec(t *testing.T, f *fakeHik) ActivateSpec {
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	host, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	p, _ := strconv.Atoi(port)
	return ActivateSpec{Vendor: model.VendorHikvision, Host: host, Port: p, Password: "Cam-pass42"}
}

func TestActivateHikvision(t *testing.T) {
	f := &fakeHik{}
	if err := Activate(context.Background(), hikSpec(t, f)); err != nil {
		t.Fatal(err)
	}
	if !f.active || f.password != "Cam-pass42" {
		t.Fatalf("device got %q active=%v", f.password, f.active)
	}
	// 16 characters is the limit and still one AES block after the prefix.
	f2 := &fakeHik{}
	s := hikSpec(t, f2)
	s.Password = "Abcdefgh12345!@#"
	if err := Activate(context.Background(), s); err != nil || f2.password != s.Password {
		t.Fatalf("16 chars: %v %q", err, f2.password)
	}
}

func TestActivateHikvisionAlreadyActive(t *testing.T) {
	if err := Activate(context.Background(), hikSpec(t, &fakeHik{active: true})); !errors.Is(err, ErrAlreadyActive) {
		t.Fatalf("got %v", err)
	}
}

func TestActivationProblem(t *testing.T) {
	if ActivationProblem(model.VendorHikvision, "Abcdefgh12345!@#x") == "" {
		t.Error("17 characters is too long for Hikvision")
	}
	if ActivationProblem(model.VendorDahua, "Abcdefgh12345!@#x") != "" {
		t.Error("17 characters is fine for Dahua")
	}
	if ActivationProblem(model.VendorDahua, "Mật-khẩu-123") == "" {
		t.Error("accents are refused")
	}
	var inv *Invalid
	err := Activate(context.Background(), ActivateSpec{Vendor: model.VendorHikvision, Password: "short"})
	if !errors.As(err, &inv) {
		t.Errorf("weak password: %v", err)
	}
	if err := Activate(context.Background(), ActivateSpec{Vendor: model.VendorONVIF, Password: "Cam-pass42"}); !errors.Is(err, ErrActivateUnsupported) {
		t.Errorf("onvif: %v", err)
	}
}

// fakeDahua answers the DHIP DevInit exchange like the camera in
// rooterkyberian/dahua-tools.
type fakeDahua struct {
	key     *rsa.PrivateKey
	ciphers []string
	got     map[string]string
	inited  bool
}

func (f *fakeDahua) call(ctx context.Context, host, mac string, body []byte, match func([]byte) bool) ([]byte, error) {
	var req struct {
		Method string         `json:"method"`
		Params map[string]any `json:"params"`
		MAC    string         `json:"mac"`
	}
	if err := json.Unmarshal(body, &req); err != nil || req.MAC != "aa:bb:cc:00:11:22" {
		return nil, fmt.Errorf("bad request %s", body)
	}
	var reply map[string]any
	switch req.Method {
	case "Security.getEncryptInfo":
		reply = map[string]any{"method": "client.notifyEncryptInfo", "mac": mac, "params": map[string]any{
			"pub": fmt.Sprintf("N:%X,E:%X", f.key.N, f.key.E), "cipher": f.ciphers}}
	case "DevInit.account":
		if req.Params["cipher"] != "RPAC-256" {
			return nil, fmt.Errorf("cipher %v", req.Params["cipher"])
		}
		salt, _ := hex.DecodeString(req.Params["salt"].(string))
		k, err := rsa.DecryptPKCS1v15(nil, f.key, salt)
		if err != nil || len(k) != 32 {
			return nil, fmt.Errorf("salt: %v", err)
		}
		ct, _ := base64.StdEncoding.DecodeString(req.Params["content"].(string))
		blk, _ := aes.NewCipher(k)
		pt := make([]byte, len(ct))
		cipher.NewCBCDecrypter(blk, []byte("0000000000000000")).CryptBlocks(pt, ct)
		f.got = map[string]string{}
		if err := json.Unmarshal(bytes.TrimRight(bytes.TrimRight(pt, "\x00"), "\n"), &f.got); err != nil {
			return nil, fmt.Errorf("content: %v", err)
		}
		ok := !f.inited
		f.inited = true
		reply = map[string]any{"method": "client.notifyDevInit", "mac": mac, "params": map[string]any{"result": ok}}
	default:
		return nil, fmt.Errorf("method %s", req.Method)
	}
	b, _ := json.Marshal(reply)
	if !match(b) {
		return nil, fmt.Errorf("reply not matched: %s", b)
	}
	return b, nil
}

func TestActivateDahua(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	f := &fakeDahua{key: key, ciphers: []string{"AES", "RPAC-256"}}
	s := ActivateSpec{Vendor: model.VendorDahua, Host: "192.168.1.108", MAC: "AA:BB:CC:00:11:22", Password: "Cam-pass42", DHIP: f.call}
	if err := Activate(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if f.got["name"] != "admin" || f.got["pwd"] != "Cam-pass42" {
		t.Fatalf("device got %v", f.got)
	}
	if err := Activate(context.Background(), s); err == nil {
		t.Fatal("second setup should fail")
	}
}

func TestActivateDahuaNeedsKnownCipher(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 1024)
	f := &fakeDahua{key: key, ciphers: []string{"ROAE-256"}}
	s := ActivateSpec{Vendor: model.VendorDahua, Host: "192.168.1.108", MAC: "aa:bb:cc:00:11:22", Password: "Cam-pass42", DHIP: f.call}
	if err := Activate(context.Background(), s); !errors.Is(err, ErrActivateUnsupported) {
		t.Fatalf("got %v", err)
	}
	s.MAC = ""
	var inv *Invalid
	if err := Activate(context.Background(), s); !errors.As(err, &inv) {
		t.Fatalf("no MAC: %v", err)
	}
}
