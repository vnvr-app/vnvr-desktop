package hub

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
)

// testLicence signs a licence the way relay/cmd/vnvr-licence does.
func testLicence(t *testing.T, hub string, exp time.Time) string {
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	p, _ := json.Marshal(proto.Licence{ID: "lic_t", Hub: hub, Plan: "cloud", TURNBytes: 100e9, TURNSessions: 8, Expires: exp.Unix()})
	sig := ed25519.Sign(key, append([]byte("vnvr-licence-v1\n"), p...))
	b := base64.RawURLEncoding
	return "vnvr1." + b.EncodeToString(p) + "." + b.EncodeToString(sig)
}

func TestCloud(t *testing.T) {
	s, fs, _ := newService(t)
	c := s.Cloud()
	if c.RelayMode != rpc.RelayCloud || c.Plan != "" || c.Usage != nil || c.Licence != nil || c.UpgradeURL != "https://vnvr.app/cloud" {
		t.Fatalf("standalone %+v", c)
	}
	lic := testLicence(t, "aaaaaaaaaaaaaaaa", time.Now().Add(time.Hour))
	if _, err := call[rpc.HubCloud](t, s.licenceSet, rpc.HubCloudLicenceParams{Licence: lic}); code(err) != rpc.CodeInvalid {
		t.Fatalf("licence before Hub: %v", err)
	}
	st, err := call[rpc.HubStatus](t, s.configSet, rpc.HubConfigSetParams{Role: ptr(rpc.RoleHub)})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"hello", lic, testLicence(t, st.HubID, time.Now().Add(-time.Hour))} {
		if _, err := call[rpc.HubCloud](t, s.licenceSet, rpc.HubCloudLicenceParams{Licence: bad}); code(err) != rpc.CodeInvalid {
			t.Fatalf("accepted %q: %v", bad, err)
		}
	}
	good := testLicence(t, st.HubID, time.Now().Add(30*24*time.Hour))
	c, err = call[rpc.HubCloud](t, s.licenceSet, rpc.HubCloudLicenceParams{Licence: "  " + good + "\n"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Licence == nil || c.Licence.Status != "pending" || c.Licence.TURNBytes != 100e9 || c.Licence.ID != "lic_t" {
		t.Fatalf("saved %+v", c.Licence)
	}
	fs.mu.Lock()
	sent := fs.licence
	fs.usage = &proto.RelayUsage{Plan: "cloud", Licence: "ok", Metered: true, TURNBytesUsed: 5e9, TURNBytesCap: 100e9,
		PeriodStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix(), ResetAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()}
	fs.mu.Unlock()
	if sent != good {
		t.Fatalf("relay got licence %q", sent)
	}
	if b, err := s.o.Vault.Get(keyLicence); err != nil || string(b) != good {
		t.Fatal("not in vault", err)
	}
	c = s.Cloud()
	if c.Plan != "cloud" || c.Licence.Status != "ok" || c.Usage == nil || c.Usage.TURNBytesUsed != 5e9 ||
		!c.Usage.ResetAt.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) || c.RelayState != "online" {
		t.Fatalf("with usage %+v %+v", c, c.Usage)
	}
	// A new instance loads the licence from the vault.
	s2, err := New(s.ctx, s.o)
	if err != nil || s2.licence != good {
		t.Fatal("licence not reloaded", err)
	}
	// Removing it reconnects without a licence.
	c, err = call[rpc.HubCloud](t, s.licenceSet, rpc.HubCloudLicenceParams{})
	if err != nil || c.Licence != nil {
		t.Fatalf("remove %+v %v", c, err)
	}
	fs.mu.Lock()
	sent = fs.licence
	fs.mu.Unlock()
	if sent != "" {
		t.Fatal("licence still sent")
	}
	if _, err := s.o.Vault.Get(keyLicence); err == nil {
		t.Fatal("licence still in vault")
	}
	if _, err := call[rpc.HubCloud](t, s.licenceSet, rpc.HubCloudLicenceParams{}); err != nil {
		t.Fatal("removing twice", err)
	}
}
