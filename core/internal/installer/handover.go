package installer

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/vnvr-app/vnvr-desktop/core/internal/hub/proto"
	"github.com/vnvr-app/vnvr-desktop/core/internal/installer/handover"
)

// channels reads the channel names from a device's cached copy (the JSON
// Direct.Add returned).
func channels(cached json.RawMessage) []handover.Channel {
	var c struct {
		Channels []struct {
			Index int    `json:"index"`
			Name  string `json:"name"`
		} `json:"channels"`
	}
	if len(cached) == 0 || json.Unmarshal(cached, &c) != nil {
		return nil
	}
	var out []handover.Channel
	for _, ch := range c.Channels {
		if len(out) < handover.MaxChannels {
			out = append(out, handover.Channel{N: ch.Index, Name: handover.CleanText(ch.Name, maxName)})
		}
	}
	slices.SortFunc(out, func(a, b handover.Channel) int { return a.N - b.N })
	return out
}

func packaged(d Device, withPassword bool) handover.Device {
	out := handover.Device{
		ID: d.ID, Name: handover.CleanText(d.Name, maxName), Link: d.Link, Vendor: d.Vendor, Serial: d.Serial,
		User: d.User, Channels: channels(d.Cached),
	}
	if withPassword {
		out.Password = d.Password
	}
	if d.Link == "address" {
		host, port := hostPort(d)
		out.Host, out.Port = &host, &port
		if d.RTSPPort != 0 {
			rtsp := d.RTSPPort
			out.RTSPPort = &rtsp
		}
	}
	return out
}

// hostPort takes a stored address apart the way Direct.Add does: devices
// kept from before may still hold what was typed ("http://name:8080/").
func hostPort(d Device) (string, int) {
	host, port := d.Host, d.Port
	if i := strings.Index(host, "://"); i >= 0 {
		host = host[i+3:]
	}
	host = strings.TrimSuffix(host, "/")
	if h, p, err := net.SplitHostPort(host); err == nil {
		host = h
		if port == 0 {
			port, _ = strconv.Atoi(p)
		}
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if port == 0 {
		port = 80
	}
	return host, port
}

// ---- the installer's side ----

type readCodeParams struct {
	ReceiveLink string `json:"receiveLink"`
}

type readCodeResult struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Exp         int64  `json:"exp"`
}

// readCode shows whose code this is, so the installer can compare the
// fingerprint before anything is sealed.
func (s *Service) readCode(p readCodeParams) (any, error) {
	l, err := handover.ParseReceiveLink(p.ReceiveLink, s.now())
	if err != nil {
		return nil, err
	}
	return readCodeResult{Name: l.Name, Fingerprint: handover.Fingerprint(l.Pub), Exp: l.Exp}, nil
}

type buildParams struct {
	ProjectIDs []string `json:"projectIds"`
	// DeviceIDs are the chosen devices; left out means every device of the
	// projects, [] none (an update that only removes).
	DeviceIDs   []string `json:"deviceIds"`
	ReceiveLink string   `json:"receiveLink"`
	// ReceiverFingerprint is the one of handover.readCode that the installer
	// confirmed; it must be the link's.
	ReceiverFingerprint string `json:"receiverFingerprint"`
	WithPassword        bool   `json:"withPassword"`
	KeepsPassword       bool   `json:"keepsPassword"`
	Installer           struct {
		Name  string `json:"name"`
		Phone string `json:"phone"`
	} `json:"installer"`
}

type buildResult struct {
	Packet              string `json:"packet"` // content of the .vnvrh file
	QRLink              string `json:"qrLink,omitempty"`
	Fingerprint         string `json:"fingerprint"`         // the installer's
	ReceiverFingerprint string `json:"receiverFingerprint"` // the receive code's
}

func (s *Service) build(p buildParams) (any, error) {
	now := s.now()
	link, err := handover.ParseReceiveLink(p.ReceiveLink, now)
	if err != nil {
		return nil, err
	}
	if digits(p.ReceiverFingerprint) != digits(handover.Fingerprint(link.Pub)) {
		return nil, invalid("Confirm the receiving device's code first")
	}
	name := handover.CleanText(p.Installer.Name, maxName)
	if name == "" || tooLong(maxName, p.Installer.Name, p.Installer.Phone) {
		return nil, invalid("installer name")
	}
	if len(p.ProjectIDs) == 0 {
		return nil, invalid("Choose a project")
	}
	if len(p.ProjectIDs) > handover.MaxProjects || len(p.DeviceIDs) > handover.MaxDevices {
		return nil, handover.ErrTooLarge
	}
	var res buildResult
	err = s.update(func(st *state) error {
		var key ed25519.PrivateKey
		if st.Key == "" {
			_, k, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				return ErrSave
			}
			key, st.Key = k, proto.B64(k.Seed())
		} else if key, err = handover.Key(st.Key); err != nil {
			return ErrRead
		}
		payload := &handover.Payload{
			V: handover.Version, Type: handover.Type,
			TS: now.Unix(), Exp: now.Add(handover.PackageTTL).Unix(),
			Installer: handover.Installer{Name: name, Phone: handover.CleanText(p.Installer.Phone, maxName), KeepsPassword: p.KeepsPassword},
		}
		chosen := map[string]bool{}
		for i, id := range p.ProjectIDs {
			pr := st.project(id)
			if pr == nil || slices.Contains(p.ProjectIDs[:i], id) {
				return invalid("project")
			}
			r := st.record(id)
			out := handover.Project{ID: pr.ID, Name: handover.CleanText(pr.Name, maxName), Address: handover.CleanText(pr.Address, maxText), Devices: []handover.Device{}, Removed: []string{}}
			var present, sent []string
			hashes, current := map[string]string{}, st.deviceHashes(id)
			for _, d := range st.Devices {
				if d.ProjectID != id || d.RemovedAt != 0 || d.Mine || d.Vendor == vendorRTSP {
					continue
				}
				present = append(present, d.ID)
				if p.DeviceIDs == nil || slices.Contains(p.DeviceIDs, d.ID) {
					dev := packaged(d, p.WithPassword)
					if !handover.CheckDevice(&dev) {
						return invalid("A device has an address, serial number or login that cannot be handed over")
					}
					out.Devices = append(out.Devices, dev)
					hashes[d.ID] = current[d.ID]
					sent = append(sent, d.ID)
					chosen[d.ID] = true
				}
			}
			for _, old := range r.Issued {
				if !slices.Contains(present, old) {
					out.Removed = append(out.Removed, old)
				}
			}
			// Only the latest removals fit; older ones have long been sent.
			if n := len(out.Removed) - handover.MaxRemoved; n > 0 {
				out.Removed = out.Removed[n:]
			}
			if len(out.Devices) == 0 && len(out.Removed) == 0 {
				return invalid("Nothing to hand over in this project")
			}
			// Same content, same revision; anything else is a new one.
			hash := hashOf([]any{out, pr.WarrantyMonths, payload.Installer})
			if hash != r.BuiltHash {
				pr.Revision++
				r.BuiltHash = hash
			}
			out.Revision = pr.Revision
			if pr.WarrantyMonths > 0 {
				from := now
				if r.FirstDelivered != 0 {
					from = time.UnixMilli(r.FirstDelivered)
				}
				out.WarrantyUntil = from.AddDate(0, pr.WarrantyMonths, 0).Format("2006-01-02")
			}
			payload.Projects = append(payload.Projects, out)

			for _, did := range sent {
				if !slices.Contains(r.Issued, did) {
					r.Issued = append(r.Issued, did)
				}
			}
			r.Pending = &pending{
				Handover: Handover{
					ProjectID: id, Revision: pr.Revision, DeviceIDs: append([]string{}, sent...),
					ReceiverFingerprint: handover.Fingerprint(link.Pub),
					WithPassword:        p.WithPassword, InstallerKeeps: p.KeepsPassword,
					At: now.UnixMilli(), ReceiverName: handover.CleanText(link.Name, maxName),
				},
				Hashes: hashes, Removed: out.Removed,
			}
		}
		// A chosen device outside the chosen projects would be left out silently.
		for _, id := range p.DeviceIDs {
			if !chosen[id] {
				return invalid("A chosen device is not in the chosen projects")
			}
		}
		pkt, err := handover.Seal(key, link.Pub, payload, rand.Reader)
		if err != nil {
			return err
		}
		b, err := json.Marshal(pkt)
		if err != nil {
			return ErrSave
		}
		res = buildResult{
			Packet: string(b), QRLink: handover.QRLink(b),
			Fingerprint:         handover.Fingerprint(key.Public().(ed25519.PublicKey)),
			ReceiverFingerprint: handover.Fingerprint(link.Pub),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

type deliveredParams struct {
	ProjectIDs   []string `json:"projectIds"`
	ReceiverName string   `json:"receiverName"`
}

// delivered marks the last package built for each project as handed over.
func (s *Service) delivered(p deliveredParams) (any, error) {
	if len(p.ProjectIDs) == 0 || tooLong(maxName, p.ReceiverName) {
		return nil, invalid("parameters")
	}
	at := s.now().UnixMilli()
	return nil, s.update(func(st *state) error {
		for _, id := range p.ProjectIDs {
			r := st.Records[id]
			if st.project(id) == nil || r == nil || r.Pending == nil {
				return invalid("No package was made for this project")
			}
			h := r.Pending.Handover
			h.At, h.ReceiverName = at, p.ReceiverName
			st.Handovers = append(st.Handovers, h)
			// The customer now has what was sent, on top of earlier
			// deliveries; devices left out stay as they were, or unknown.
			if r.Delivered == nil {
				r.Delivered = map[string]string{}
			}
			maps.Copy(r.Delivered, r.Pending.Hashes)
			for _, gone := range r.Pending.Removed {
				delete(r.Delivered, gone)
			}
			r.Pending = nil
			if r.FirstDelivered == 0 {
				r.FirstDelivered = at
			}
		}
		return nil
	})
}

// digits drops the grouping of a fingerprint.
func digits(s string) string { return strings.Join(strings.Fields(s), "") }

// ---- the customer's side ----

type receiveParams struct {
	DeviceName string `json:"deviceName"`
	TTLSeconds int    `json:"ttlSeconds"`
}

type receiveResult struct {
	Link        string `json:"link"`
	Secret      string `json:"secret"`
	Exp         int64  `json:"exp"`
	Fingerprint string `json:"fingerprint"`
}

func (s *Service) receiveCode(p receiveParams) (any, error) {
	ttl := time.Duration(min(max(p.TTLSeconds, 0), int(handover.MaxCodeTTL/time.Second))) * time.Second
	l, secret, err := handover.NewReceiveCode(strings.TrimSpace(p.DeviceName), ttl, s.now())
	if err != nil {
		return nil, err
	}
	return receiveResult{Link: l.String(), Secret: secret, Exp: l.Exp, Fingerprint: handover.Fingerprint(l.Pub)}, nil
}

type handoverOpenParams struct {
	Packet string `json:"packet"`
	Link   string `json:"link"`
	Secret string `json:"secret"`
	// Known is what this device accepted before, for the projects' states.
	Known []handover.Known `json:"known"`
}

type handoverOpenResult struct {
	Payload      *handover.Payload       `json:"payload"`
	InstallerKey string                  `json:"installerKey"`
	Fingerprint  string                  `json:"fingerprint"` // the installer's
	Projects     []handover.ProjectState `json:"projects"`
}

func (s *Service) handoverOpen(p handoverOpenParams) (any, error) {
	in := p.Packet
	if in == "" {
		in = p.Link
	}
	pkt, err := handover.ParsePacket(in)
	if err != nil {
		return nil, err
	}
	key, err := handover.Key(p.Secret)
	if err != nil {
		return nil, err
	}
	payload, sender, err := handover.Open(key, pkt, s.now())
	if err != nil {
		return nil, err
	}
	installerKey := proto.B64(sender)
	return handoverOpenResult{
		Payload: payload, InstallerKey: installerKey, Fingerprint: handover.Fingerprint(sender),
		Projects: handover.Compare(p.Known, installerKey, payload),
	}, nil
}
