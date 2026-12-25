package security

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Ports are the TCP ports the generic check connects to. A plain TCP connect
// tells whether something listens; nothing is sent.
var Ports = map[string]int{"telnet": 23, "ssh": 22, "https": 443}

// PortTimeout bounds one TCP connect.
const PortTimeout = 2 * time.Second

// Dialer connects like net.Dialer.DialContext; tests replace it.
type Dialer func(ctx context.Context, network, addr string) (net.Conn, error)

// OpenPorts connects to each port in Ports on host and reports which accept
// a TCP connection. The connection is closed at once.
func OpenPorts(ctx context.Context, dial Dialer, host string, ports map[string]int) map[string]bool {
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	out := map[string]bool{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for name, port := range ports {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, PortTimeout)
			defer cancel()
			c, err := dial(cctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
			open := err == nil
			if c != nil {
				c.Close()
			}
			mu.Lock()
			out[name] = open
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

// onvifGetDeviceInformation is sent without any credentials. ONVIF puts
// GetDeviceInformation in the READ_SYSTEM class, which needs a user; a device
// that answers it anonymously has ONVIF authentication turned off, so anyone
// on the network can also get the stream addresses. [CẦN KIỂM CHỨNG] on
// devices that answer only GetSystemDateAndTime anonymously, as they should.
const onvifGetDeviceInformation = `<?xml version="1.0" encoding="UTF-8"?>` +
	`<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope">` +
	`<s:Body><GetDeviceInformation xmlns="http://www.onvif.org/ver10/device/wsdl"/></s:Body></s:Envelope>`

// ONVIFAnonymous asks the device's ONVIF service for its information without
// a user. It returns true when the device answers with the information,
// false when it asks for credentials, and ok=false when there is no ONVIF
// service to ask (or the answer is unclear).
func ONVIFAnonymous(ctx context.Context, client *http.Client, baseURL string) (anonymous, ok bool) {
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	// Never follow redirects with this request.
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/onvif/device_service", bytes.NewReader([]byte(onvifGetDeviceInformation)))
	if err != nil {
		return false, false
	}
	req.Header.Set("Content-Type", `application/soap+xml; charset=utf-8; action="http://www.onvif.org/ver10/device/wsdl/GetDeviceInformation"`)
	resp, err := c.Do(req)
	if err != nil {
		return false, false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusOK && bytes.Contains(body, []byte("GetDeviceInformationResponse")):
		return true, true
	case resp.StatusCode == http.StatusUnauthorized,
		bytes.Contains(body, []byte("NotAuthorized")),
		bytes.Contains(body, []byte("FailedAuthentication")),
		bytes.Contains(body, []byte("Sender not Authorized")):
		return false, true
	}
	return false, false
}
