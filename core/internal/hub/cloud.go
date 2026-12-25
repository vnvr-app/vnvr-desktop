package hub

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/cloud"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/identity"
	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/rpc"
	"github.com/vnvr-app/vnvr-desktop/core/internal/vault"
)

// keyLicence is the vault key of the VNVR Cloud licence (docs/reference/relay-licence.md).
const keyLicence = "hub/licence"

// keyFreeLicence is the vault key of the free tier's licence.
const keyFreeLicence = "hub/free-licence"

// keyAccount is the vault key of the signed-in account's address.
const keyAccount = "hub/account"

// Account is the part of cloud.Client a Hub uses.
type Account interface {
	FreeLicence(ctx context.Context, hubKey ed25519.PrivateKey) (licence, email string, err error)
	LoginStart(ctx context.Context, hubKey ed25519.PrivateKey, name string) (cloud.Login, error)
	SignOut(ctx context.Context, hubKey ed25519.PrivateKey, del bool) error
}

const (
	// registerBefore renews the free licence this long before it expires.
	registerBefore = 7 * 24 * time.Hour
	registerRetry  = time.Hour
	// registerCheck is how often a signed-in Hub asks again: signing it out
	// or deleting the account on vnvr.app takes hold this soon.
	registerCheck = 24 * time.Hour
)

// licenceExpires is when token stops being valid; zero if it is not one.
func licenceExpires(token string) time.Time {
	l, err := proto.ParseLicence(token)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(l.Expires, 0)
}

// cloudLicence is what the Hub shows VNVR's relay: the bought licence while
// it is valid, else the free one.
func (s *Service) cloudLicence(paid string) string {
	s.mu.Lock()
	free := s.free
	s.mu.Unlock()
	if free != "" && (paid == "" || !s.now().Before(licenceExpires(paid))) {
		return free
	}
	return paid
}

// refreshLicence gives the relay another licence when the one it has stopped
// being the right one: a bought licence expires while the Hub runs.
func (s *Service) refreshLicence() {
	s.mu.Lock()
	paid, sent := s.licence, s.sentLicence
	on := s.started && s.role == rpc.RoleHub && s.hubKey != nil && s.relay.Mode == rpc.RelayCloud && !s.signedOutLocked(s.relay.Mode)
	s.mu.Unlock()
	if on && s.cloudLicence(paid) != sent {
		s.apply()
		s.CloudChanged()
	}
}

// signedOutLocked says the relay of this mode is VNVR's and nobody has signed
// in: the Hub may not use it. s.mu is held.
func (s *Service) signedOutLocked(mode string) bool {
	return s.o.Account != nil && mode == rpc.RelayCloud && s.email == ""
}

// register gets or renews the free licence in the background when a signed-in
// Hub uses VNVR Cloud, and checks daily that it is still signed in. Without it the relay gives no TURN; direct connections
// still work.
func (s *Service) register() {
	if s.o.Account == nil {
		return
	}
	s.mu.Lock()
	key, now := s.hubKey, s.now()
	if key == nil || s.role != rpc.RoleHub || s.relay.Mode != rpc.RelayCloud || s.registering ||
		now.Before(s.registerAt) {
		s.mu.Unlock()
		return
	}
	s.registering, s.registerAt = true, now.Add(registerRetry)
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
		defer cancel()
		changed, err := s.fetchLicence(ctx, key)
		s.mu.Lock()
		s.registering = false
		if err == nil {
			s.registerAt = s.now().Add(registerCheck)
		}
		s.mu.Unlock()
		if err != nil && !errors.Is(err, cloud.ErrLoginRequired) {
			s.log.Warn("cannot register with VNVR Cloud", "err", err)
		}
		if changed {
			s.apply()
			s.CloudChanged()
		}
	}()
}

// fetchLicence asks for the Hub's licence and keeps the answer; changed says
// whether the relay and the UI now have something else to be told.
func (s *Service) fetchLicence(ctx context.Context, key ed25519.PrivateKey) (changed bool, err error) {
	tok, email, err := s.o.Account.FreeLicence(ctx, key)
	if errors.Is(err, cloud.ErrLoginRequired) {
		return s.forgetAccount(), err
	}
	if errors.Is(err, cloud.ErrUpgradeRequired) {
		// The account stays; the licence goes, so the relay stops serving.
		return s.dropLicence(), err
	}
	if err != nil {
		return false, err
	}
	l, err := proto.ParseLicence(tok)
	if err != nil {
		return false, err
	}
	if l.Hub != proto.ID(key.Public().(ed25519.PublicKey)) {
		return false, errors.New("licence is for another Hub")
	}
	// The daily check gets a new licence each time; the one in use is kept
	// until it is due, so the relay connection is left alone.
	s.mu.Lock()
	keep := s.email == email && s.now().Add(registerBefore).Before(licenceExpires(s.free))
	s.mu.Unlock()
	if keep {
		return false, nil
	}
	if err := s.o.Vault.Put(keyFreeLicence, []byte(tok)); err != nil {
		return false, err
	}
	if err := s.o.Vault.Put(keyAccount, []byte(email)); err != nil {
		return false, err
	}
	s.mu.Lock()
	s.free, s.email = tok, email
	s.mu.Unlock()
	s.log.Info("registered with VNVR Cloud")
	return true, nil
}

// dropLicence drops the free licence and keeps the account; it says whether
// there was one.
func (s *Service) dropLicence() bool {
	s.mu.Lock()
	had := s.free != ""
	s.free = ""
	s.mu.Unlock()
	if err := s.o.Vault.Delete(keyFreeLicence); err != nil && !errors.Is(err, vault.ErrNotFound) {
		s.log.Warn("cannot drop the VNVR Cloud licence", "err", err)
	}
	return had
}

// forgetAccount drops the free licence and the account; it says whether there
// was anything to drop.
func (s *Service) forgetAccount() bool {
	s.mu.Lock()
	had := s.free != "" || s.email != ""
	s.free, s.email = "", ""
	s.mu.Unlock()
	for _, k := range []string{keyFreeLicence, keyAccount} {
		if err := s.o.Vault.Delete(k); err != nil && !errors.Is(err, vault.ErrNotFound) {
			s.log.Warn("cannot forget the VNVR Cloud account", "err", err)
		}
	}
	return had
}

var errCloudUnreachable = rpc.NewError(rpc.CodeUnreachable, "Cannot reach VNVR Cloud. Check the internet connection and try again")

// accountKey is the Hub key, made now if this machine never was a Hub: one
// signs in before turning the Hub on.
func (s *Service) accountKey() (ed25519.PrivateKey, error) {
	s.mu.Lock()
	key := s.hubKey
	s.mu.Unlock()
	if key != nil {
		return key, nil
	}
	k, err := identity.Load(s.o.Vault, identity.HubKey)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.hubKey = k
	s.mu.Unlock()
	return k, nil
}

// cloudHub is the Hub key and name, to sign in with. Any relay may be chosen
// at that moment: VNVR Cloud is only used once someone is signed in.
func (s *Service) cloudHub() (ed25519.PrivateKey, string, error) {
	if s.o.Account == nil {
		return nil, "", errNoCloud
	}
	s.mu.Lock()
	name := s.name
	s.mu.Unlock()
	key, err := s.accountKey()
	return key, name, err
}

// cancelLogin stops waiting for a sign-in.
func (s *Service) cancelLogin() {
	s.mu.Lock()
	stop := s.stopLogin
	s.login, s.stopLogin = nil, nil
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Service) loginStart(ctx context.Context, _ *rpc.Session, _ json.RawMessage) (any, error) {
	key, name, err := s.cloudHub()
	if err != nil {
		return nil, err
	}
	s.cancelLogin()
	l, err := s.o.Account.LoginStart(ctx, key, name)
	if err != nil {
		s.log.Warn("cannot start a VNVR Cloud sign-in", "err", err)
		return nil, errCloudUnreachable
	}
	wait, stop := context.WithDeadline(s.ctx, l.Expires)
	pending := &rpc.CloudLogin{URL: l.URL, Code: l.Code, Expires: l.Expires}
	s.mu.Lock()
	s.login, s.stopLogin = pending, stop
	s.mu.Unlock()
	go s.awaitLogin(wait, key, pending)
	s.CloudChanged()
	return s.Cloud(), nil
}

// awaitLogin asks for the licence until the person finished in the browser.
func (s *Service) awaitLogin(ctx context.Context, key ed25519.PrivateKey, pending *rpc.CloudLogin) {
	every := s.o.LoginPoll
	if every <= 0 {
		every = 3 * time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	mine := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.login == pending
	}
	for {
		select {
		case <-ctx.Done():
			if mine() { // expired, not replaced or cancelled
				s.cancelLogin()
				s.CloudChanged()
			}
			return
		case <-tick.C:
		}
		if _, err := s.fetchLicence(ctx, key); err == nil && mine() {
			s.cancelLogin()
			s.useCloudRelay(ctx)
			s.apply()
			s.CloudChanged()
			return
		}
	}
}

// useCloudRelay moves a LAN-only Hub onto VNVR Cloud: signing in asks for it,
// and signed out the app only offered "LAN only".
func (s *Service) useCloudRelay(ctx context.Context) {
	rc := rpc.RelayConfig{Mode: rpc.RelayCloud}
	s.mu.Lock()
	lan := s.relay.Mode == rpc.RelayLAN
	s.mu.Unlock()
	if !lan || checkRelay(&rc) != nil {
		return
	}
	v, _ := json.Marshal(rc)
	// The login's context ends with the sign-in; the choice must be kept.
	if err := s.o.Store.SetSetting(context.WithoutCancel(ctx), keyRelay, string(v)); err != nil {
		s.log.Warn("cannot turn VNVR Cloud on", "err", err)
		return
	}
	s.mu.Lock()
	s.relay = rc
	s.mu.Unlock()
	s.Changed()
}

func (s *Service) signOut(ctx context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubCloudSignOutParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if s.o.Account == nil {
		return nil, errNoCloud
	}
	key, err := s.accountKey()
	if err != nil {
		return nil, err
	}
	s.cancelLogin()
	// The server first: a sign-out it never heard of would leave the account.
	if err := s.o.Account.SignOut(ctx, key, p.Delete); err != nil {
		s.log.Warn("cannot sign out of VNVR Cloud", "err", err)
		return nil, errCloudUnreachable
	}
	s.forgetAccount()
	s.apply()
	s.CloudChanged()
	return s.Cloud(), nil
}

func (s *Service) registerCloud(srv *rpc.Server) {
	srv.Handle(rpc.MethodHubCloud, func(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
		var p rpc.HubCloudParams
		if len(raw) > 0 && string(raw) != "null" {
			if err := rpc.DecodeParams(raw, &p); err != nil {
				return nil, err
			}
		}
		if p.Refresh && s.o.Sessions != nil && s.Role() == rpc.RoleHub {
			go s.o.Sessions.AskUsage() // the answer comes as hub.cloud.changed
		}
		return s.Cloud(), nil
	})
	srv.Handle(rpc.MethodHubCloudLicence, s.licenceSet)
	srv.Handle(rpc.MethodHubCloudLogin, s.loginStart)
	srv.Handle(rpc.MethodHubCloudLoginCancel, func(context.Context, *rpc.Session, json.RawMessage) (any, error) {
		s.cancelLogin()
		s.CloudChanged()
		return s.Cloud(), nil
	})
	srv.Handle(rpc.MethodHubCloudSignOut, s.signOut)
}

// CloudChanged notifies the UI (called by Sessions on relay reports).
func (s *Service) CloudChanged() {
	s.o.Notify(rpc.NotifyHubCloud, s.Cloud())
}

// Cloud is the VNVR Cloud state of this Hub.
func (s *Service) Cloud() rpc.HubCloud {
	s.mu.Lock()
	out := rpc.HubCloud{RelayMode: s.relay.Mode, RelayState: "off", UpgradeURL: rpc.CloudUpgradeURL}
	role, lic, hasRelay := s.role, s.licence, s.relay.URL != ""
	if s.o.Account != nil {
		out.Account = &rpc.CloudAccount{Email: s.email, Login: s.login}
	}
	s.mu.Unlock()
	var u *proto.RelayUsage
	if role == rpc.RoleHub && hasRelay && s.o.Sessions != nil {
		out.RelayState, _ = s.o.Sessions.RelayState()
		u, out.LastLimit, out.LastLimitAt = s.o.Sessions.Usage()
	}
	if u != nil {
		out.Plan = u.Plan
		out.Usage = &rpc.CloudUsage{Metered: u.Metered, TURNBytesUsed: u.TURNBytesUsed, TURNBytesCap: u.TURNBytesCap,
			TURNSessions: u.TURNSessions, TURNSessionsCap: u.TURNSessionsCap,
			PeriodStart: time.Unix(u.PeriodStart, 0).UTC(), ResetAt: time.Unix(u.ResetAt, 0).UTC()}
	}
	if lic != "" {
		if l, err := proto.ParseLicence(lic); err == nil {
			cl := &rpc.CloudLicence{ID: l.ID, Plan: l.Plan, TURNBytes: l.TURNBytes, TURNSessions: l.TURNSessions,
				Expires: time.Unix(l.Expires, 0).UTC(), Status: "pending"}
			switch {
			case !s.now().Before(cl.Expires):
				// The relay then sees the free licence, not this one.
				cl.Status = "expired"
			case u != nil && u.Licence != "":
				cl.Status = u.Licence
			}
			out.Licence = cl
		}
	}
	return out
}

func (s *Service) licenceSet(_ context.Context, _ *rpc.Session, raw json.RawMessage) (any, error) {
	var p rpc.HubCloudLicenceParams
	if err := rpc.DecodeParams(raw, &p); err != nil {
		return nil, err
	}
	if p.Licence == "" {
		if err := s.o.Vault.Delete(keyLicence); err != nil && !errors.Is(err, vault.ErrNotFound) {
			return nil, err
		}
		s.mu.Lock()
		s.licence = ""
		s.mu.Unlock()
		s.log.Info("VNVR Cloud licence removed")
	} else {
		l, err := proto.ParseLicence(p.Licence)
		if err != nil {
			return nil, rpc.NewError(rpc.CodeInvalid, "This is not a VNVR Cloud licence key")
		}
		s.mu.Lock()
		key := s.hubKey
		s.mu.Unlock()
		if key == nil {
			return nil, rpc.NewError(rpc.CodeInvalid, "Make this computer a Hub first")
		}
		if l.Hub != proto.ID(key.Public().(ed25519.PublicKey)) {
			return nil, rpc.NewError(rpc.CodeInvalid, "This licence key is for another Hub")
		}
		if time.Now().Unix() >= l.Expires {
			return nil, rpc.NewError(rpc.CodeInvalid, "This licence key has expired")
		}
		tok := []byte(trimSpace(p.Licence))
		if err := s.o.Vault.Put(keyLicence, tok); err != nil {
			return nil, err
		}
		s.mu.Lock()
		s.licence = string(tok)
		s.mu.Unlock()
		s.log.Info("VNVR Cloud licence saved", "licence", l.ID, "plan", l.Plan)
	}
	s.apply() // reconnects to the relay with the new licence
	s.CloudChanged()
	return s.Cloud(), nil
}

func trimSpace(v string) string { return strings.TrimSpace(v) }
