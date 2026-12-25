package handover

// Sending a package to a desktop on the local network. The desktop serves
// HTTPS with a self-signed certificate that carries the key of its receive
// code; the sender pins that key, so nothing else on the network can take the
// package's place (the package itself is sealed either way).

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"time"
)

// LANPath is where a waiting desktop takes the package (POST, the .vnvrh
// content as the body).
const LANPath = "/v1/handover"

// Errors of sending over the LAN.
var (
	ErrUnreachable = errors.New("Could not reach the receiving computer on this network")
	ErrBusy        = errors.New("The receiving computer already has a package waiting to be confirmed")
)

// Certificate is the TLS certificate of a waiting desktop: self-signed with
// the receive key.
func Certificate(key ed25519.PrivateKey, exp time.Time) (tls.Certificate, error) {
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "vnvr-handover"},
		NotBefore:    time.Now().Add(-MaxCodeTTL),
		NotAfter:     exp.Add(MaxCodeTTL),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// Send posts a package to the addresses of a receive code, trying each in
// turn. It succeeds once the desktop has the package; a person there still
// has to accept it.
func Send(ctx context.Context, l ReceiveLink, packet []byte) error {
	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			DialContext:       (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS13,
				// The certificate is checked by its key alone, below.
				InsecureSkipVerify: true,
				VerifyConnection: func(cs tls.ConnectionState) error {
					if len(cs.PeerCertificates) == 0 {
						return ErrUnreachable
					}
					pub, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
					if !ok || !pub.Equal(l.Pub) {
						return ErrUnreachable
					}
					return nil
				},
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for _, addr := range l.LAN {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+addr+LANPath, bytes.NewReader(packet))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()
		switch res.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusConflict:
			return ErrBusy
		case http.StatusGone:
			return ErrCodeExpired
		case http.StatusRequestEntityTooLarge:
			return ErrTooLarge
		default:
			return ErrDamaged
		}
	}
	return ErrUnreachable
}
