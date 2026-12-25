// Package mdns builds and reads the Multicast DNS (RFC 6762) and DNS-SD
// (RFC 6763) messages of VNVR Hub discovery (docs/reference/hub-discovery.md):
// the service _vnvr._tcp.local, one instance per Hub, with SRV, TXT and A
// records. The Hub side (package hub/announce) answers queries; the client
// side (package discovery) sends a query and reads the answers.
//
// Only what VNVR needs is implemented: no probing or conflict resolution
// (instance and host names carry the hub_id, so they do not collide), no
// known-answer suppression, IPv4 only.
package mdns

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
)

// Port and Group are the mDNS port and IPv4 group.
const Port = 5353

// Group is 224.0.0.251:5353.
var Group = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: Port}

const (
	serviceFQDN = "_vnvr._tcp.local."
	enumFQDN    = "_services._dns-sd._udp.local."
	// TTLs recommended by RFC 6762 §10: host-bound records 120 s, others 75 min.
	ttlHost  = 120
	ttlOther = 4500
	// Answers to legacy unicast queries (source port not 5353) must not be
	// cached longer than 10 s (RFC 6762 §6.7).
	ttlLegacy = 10
	// cacheFlush is the top bit of the class of unique records.
	cacheFlush = 0x8000
)

var (
	serviceName = dnsmessage.MustNewName(serviceFQDN)
	enumName    = dnsmessage.MustNewName(enumFQDN)
)

// Service is one Hub as advertised.
type Service struct {
	ID        string // hub_id
	Name      string // the Hub's display name
	Headscale bool
	Port      int      // direct signaling port; 0 until there is one
	IPs       []net.IP // IPv4 addresses (the one on the querier's subnet when answering)
}

// idTag is the part of the hub_id put in instance names.
func idTag(id string) string {
	if len(id) > 6 {
		return id[:6]
	}
	return id
}

// Instance is the DNS-SD instance label of a Hub: its name with the first
// characters of its hub_id, so two Hubs with the same name do not collide.
// Dots and backslashes become spaces (dnsmessage has no label escaping) and
// the name is cut at a UTF-8 boundary to fit the 63-byte label.
func Instance(name, id string) string {
	suffix := " (" + idTag(id) + ")"
	n := strings.Map(func(r rune) rune {
		if r == '.' || r == '\\' || r < 0x20 {
			return ' '
		}
		return r
	}, strings.TrimSpace(name))
	for len(n)+len(suffix) > 63 {
		_, sz := utf8.DecodeLastRuneInString(n)
		n = n[:len(n)-sz]
	}
	n = strings.TrimSpace(n)
	if n == "" {
		n = "VNVR Hub"
	}
	return n + suffix
}

// displayName recovers the Hub name from an instance label.
func displayName(instance, id string) string {
	return strings.TrimSuffix(instance, " ("+idTag(id)+")")
}

// host is the target host name of a Hub's SRV record.
func host(id string) string {
	if len(id) > 8 {
		id = id[:8]
	}
	return "vnvr-" + id + ".local."
}

func instanceFQDN(s Service) string { return Instance(s.Name, s.ID) + "." + serviceFQDN }

func txt(s Service) []string {
	t := []string{"v=1", "id=" + s.ID, "role=hub"}
	if s.Headscale {
		t = append(t, "hs=1")
	}
	return t
}

// Query is a one-question mDNS query for the VNVR service. Sent from a port
// other than 5353 it is a "legacy unicast" query: responders answer straight
// to the sender (RFC 6762 §6.7), so the client needs no shared port 5353.
func Query(id uint16) ([]byte, error) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id})
	if err := b.StartQuestions(); err != nil {
		return nil, err
	}
	if err := b.Question(dnsmessage.Question{Name: serviceName, Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET}); err != nil {
		return nil, err
	}
	return b.Finish()
}

// Reply is the answer to an incoming query.
type Reply struct {
	Msg []byte
	// Unicast is true when Msg goes back to the querier's address; false when
	// it goes to the group.
	Unicast bool
}

// Answer builds the response of service s to the query msg received from a
// source port srcPort. ok is false when the query asks nothing about s.
func Answer(msg []byte, srcPort int, s Service) (Reply, bool, error) {
	var p dnsmessage.Parser
	h, err := p.Start(msg)
	if err != nil || h.Response || h.OpCode != 0 {
		return Reply{}, false, nil
	}
	qs, err := p.AllQuestions()
	if err != nil {
		return Reply{}, false, nil
	}
	legacy := srcPort != Port
	inst := dnsmessage.MustNewName(instanceFQDN(s))
	hostN := dnsmessage.MustNewName(host(s.ID))

	var ptr, enum, srv, txtR, a bool
	unicast := legacy
	var asked []dnsmessage.Question
	for _, q := range qs {
		if q.Class&^cacheFlush != dnsmessage.ClassINET && q.Class&^cacheFlush != dnsmessage.ClassANY {
			continue
		}
		hit := true
		name := strings.ToLower(q.Name.String())
		switch {
		case name == serviceFQDN && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL):
			ptr = true
		case name == enumFQDN && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL):
			enum = true
		case strings.EqualFold(q.Name.String(), inst.String()):
			switch q.Type {
			case dnsmessage.TypeSRV:
				srv = true
			case dnsmessage.TypeTXT:
				txtR = true
			case dnsmessage.TypeALL:
				srv, txtR = true, true
			default:
				hit = false
			}
		case name == strings.ToLower(hostN.String()) && (q.Type == dnsmessage.TypeA || q.Type == dnsmessage.TypeALL):
			a = true
		default:
			hit = false
		}
		if hit {
			asked = append(asked, q)
			if q.Class&cacheFlush != 0 { // the QU bit in a question
				unicast = true
			}
		}
	}
	if len(asked) == 0 {
		return Reply{}, false, nil
	}

	hdr := dnsmessage.Header{Response: true, Authoritative: true}
	if legacy {
		hdr.ID = h.ID
	}
	b := dnsmessage.NewBuilder(nil, hdr)
	b.EnableCompression()
	if legacy {
		// A legacy response repeats the question.
		if err := b.StartQuestions(); err != nil {
			return Reply{}, false, err
		}
		for _, q := range asked {
			if err := b.Question(q); err != nil {
				return Reply{}, false, err
			}
		}
	}
	ttl := func(t uint32) uint32 {
		if legacy && t > ttlLegacy {
			return ttlLegacy
		}
		return t
	}
	class := func(unique bool) dnsmessage.Class {
		if unique && !legacy {
			return dnsmessage.ClassINET | cacheFlush
		}
		return dnsmessage.ClassINET
	}
	hdrFor := func(name dnsmessage.Name, t uint32, unique bool) dnsmessage.ResourceHeader {
		return dnsmessage.ResourceHeader{Name: name, Class: class(unique), TTL: ttl(t)}
	}
	addPTR := func() error {
		return b.PTRResource(hdrFor(serviceName, ttlOther, false), dnsmessage.PTRResource{PTR: inst})
	}
	addSRV := func() error {
		return b.SRVResource(hdrFor(inst, ttlHost, true), dnsmessage.SRVResource{Port: uint16(s.Port), Target: hostN})
	}
	addTXT := func() error {
		return b.TXTResource(hdrFor(inst, ttlOther, true), dnsmessage.TXTResource{TXT: txt(s)})
	}
	addA := func() error {
		for _, ip := range s.IPs {
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			var r dnsmessage.AResource
			copy(r.A[:], ip4)
			if err := b.AResource(hdrFor(hostN, ttlHost, true), r); err != nil {
				return err
			}
		}
		return nil
	}

	if err := b.StartAnswers(); err != nil {
		return Reply{}, false, err
	}
	var errs []error
	if enum {
		errs = append(errs, b.PTRResource(hdrFor(enumName, ttlOther, false), dnsmessage.PTRResource{PTR: serviceName}))
	}
	if ptr {
		errs = append(errs, addPTR())
	}
	if srv {
		errs = append(errs, addSRV())
	}
	if txtR {
		errs = append(errs, addTXT())
	}
	if a {
		errs = append(errs, addA())
	}
	// Additional records save the querier the follow-up queries (RFC 6763 §12).
	if err := b.StartAdditionals(); err != nil {
		return Reply{}, false, err
	}
	if ptr {
		if !srv {
			errs = append(errs, addSRV())
		}
		if !txtR {
			errs = append(errs, addTXT())
		}
	}
	if (ptr || srv) && !a {
		errs = append(errs, addA())
	}
	for _, e := range errs {
		if e != nil {
			return Reply{}, false, e
		}
	}
	out, err := b.Finish()
	if err != nil {
		return Reply{}, false, err
	}
	return Reply{Msg: out, Unicast: unicast}, true, nil
}

// Announcement is an unsolicited response announcing s, or saying goodbye
// (all TTLs 0, RFC 6762 §10.1) when goodbye is set.
func Announcement(s Service, goodbye bool) ([]byte, error) {
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{Response: true, Authoritative: true})
	b.EnableCompression()
	inst := dnsmessage.MustNewName(instanceFQDN(s))
	hostN := dnsmessage.MustNewName(host(s.ID))
	ttl := func(t uint32) uint32 {
		if goodbye {
			return 0
		}
		return t
	}
	if err := b.StartAnswers(); err != nil {
		return nil, err
	}
	if err := b.PTRResource(dnsmessage.ResourceHeader{Name: serviceName, Class: dnsmessage.ClassINET, TTL: ttl(ttlOther)}, dnsmessage.PTRResource{PTR: inst}); err != nil {
		return nil, err
	}
	if err := b.SRVResource(dnsmessage.ResourceHeader{Name: inst, Class: dnsmessage.ClassINET | cacheFlush, TTL: ttl(ttlHost)}, dnsmessage.SRVResource{Port: uint16(s.Port), Target: hostN}); err != nil {
		return nil, err
	}
	if err := b.TXTResource(dnsmessage.ResourceHeader{Name: inst, Class: dnsmessage.ClassINET | cacheFlush, TTL: ttl(ttlOther)}, dnsmessage.TXTResource{TXT: txt(s)}); err != nil {
		return nil, err
	}
	for _, ip := range s.IPs {
		if ip4 := ip.To4(); ip4 != nil {
			var r dnsmessage.AResource
			copy(r.A[:], ip4)
			if err := b.AResource(dnsmessage.ResourceHeader{Name: hostN, Class: dnsmessage.ClassINET | cacheFlush, TTL: ttl(ttlHost)}, r); err != nil {
				return nil, err
			}
		}
	}
	return b.Finish()
}

// Found is a Hub read from a response.
type Found struct {
	ID        string
	Name      string
	Headscale bool
	Port      int
	IPs       []net.IP
}

// Parse reads the Hubs announced in an mDNS response. Records about other
// services are ignored; a Hub instance without a valid TXT (v=1, id=) is
// skipped. TTL 0 (goodbye) records are skipped.
func Parse(msg []byte) ([]Found, error) {
	var p dnsmessage.Parser
	h, err := p.Start(msg)
	if err != nil {
		return nil, err
	}
	if !h.Response {
		return nil, nil
	}
	if err := p.SkipAllQuestions(); err != nil {
		return nil, err
	}
	var (
		instances []string              // lower-case instance names, in order
		orig      = map[string]string{} // lower case → as sent
		srvs      = map[string]dnsmessage.SRVResource{}
		txts      = map[string][]string{}
		addrs     = map[string][]net.IP{}
	)
	addInstance := func(n string) {
		l := strings.ToLower(n)
		if _, ok := orig[l]; !ok {
			orig[l] = n
			instances = append(instances, l)
		}
	}
	read := func(next func() (dnsmessage.ResourceHeader, error), skip func() error) error {
		for {
			rh, err := next()
			if err == dnsmessage.ErrSectionDone {
				return nil
			}
			if err != nil {
				return err
			}
			name := strings.ToLower(rh.Name.String())
			if rh.TTL == 0 {
				if err := skip(); err != nil {
					return err
				}
				continue
			}
			switch rh.Type {
			case dnsmessage.TypePTR:
				r, err := p.PTRResource()
				if err != nil {
					return err
				}
				if name == serviceFQDN {
					addInstance(r.PTR.String())
				}
			case dnsmessage.TypeSRV:
				r, err := p.SRVResource()
				if err != nil {
					return err
				}
				srvs[name] = r
			case dnsmessage.TypeTXT:
				r, err := p.TXTResource()
				if err != nil {
					return err
				}
				txts[name] = r.TXT
				if strings.HasSuffix(name, "."+serviceFQDN) {
					addInstance(rh.Name.String())
				}
			case dnsmessage.TypeA:
				r, err := p.AResource()
				if err != nil {
					return err
				}
				addrs[name] = append(addrs[name], net.IPv4(r.A[0], r.A[1], r.A[2], r.A[3]))
			default:
				if err := skip(); err != nil {
					return err
				}
			}
		}
	}
	if err := read(p.AnswerHeader, p.SkipAnswer); err != nil {
		return nil, err
	}
	if err := p.SkipAllAuthorities(); err != nil {
		return nil, err
	}
	if err := read(p.AdditionalHeader, p.SkipAdditional); err != nil {
		return nil, err
	}

	var out []Found
	for _, inst := range instances {
		kv := map[string]string{}
		for _, t := range txts[inst] {
			k, v, _ := strings.Cut(t, "=")
			kv[strings.ToLower(k)] = v
		}
		if kv["v"] != "1" || kv["id"] == "" {
			continue
		}
		f := Found{ID: kv["id"], Headscale: kv["hs"] == "1"}
		label := orig[inst]
		label = label[:len(label)-len("."+serviceFQDN)]
		f.Name = displayName(label, f.ID)
		if r, ok := srvs[inst]; ok {
			f.Port = int(r.Port)
			f.IPs = addrs[strings.ToLower(r.Target.String())]
		}
		out = append(out, f)
	}
	return out, nil
}

// String is for logs.
func (s Service) String() string {
	return fmt.Sprintf("%s %s:%s", Instance(s.Name, s.ID), host(s.ID), strconv.Itoa(s.Port))
}
