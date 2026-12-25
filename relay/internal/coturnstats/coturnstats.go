// Package coturnstats reads coturn's per-allocation traffic reports from
// Redis (coturn option redis-statsdb) and turns them into bytes per TURN
// username (docs/reference/relay-licence.md).
//
// Why Redis and not coturn's Prometheus exporter: the exporter updates its
// per-user counters only when an allocation ends, and labelling them with
// usernames is documented by coturn to leak memory with TURN REST API
// (ephemeral) usernames, which is exactly what the relay issues. The Redis
// statsdb publishes deltas while the allocation runs (about every 4096
// packets) and the rest when it closes:
//
//	channel  turn/realm/<realm>/user/<username>/allocation/<id>/traffic
//	payload  rcvp=<n>, rcvb=<n>, sentp=<n>, sentb=<n>
//
// rcvb + sentb (client side of the allocation) is everything the allocation
// carried, which is what the server sends out. total_traffic messages repeat
// the same bytes as a sum and are ignored.
//
// The client is a minimal RESP2 subscriber (AUTH + PSUBSCRIBE), so the relay
// needs no Redis library.
package coturnstats

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"time"
)

// Patterns subscribed to (with and without a realm).
var Patterns = []string{"turn/realm/*/user/*/allocation/*/traffic", "turn/user/*/allocation/*/traffic"}

// Reader subscribes to coturn's Redis statsdb.
type Reader struct {
	Addr     string // host:port
	Password string
	// OnUsage gets bytes relayed for a TURN username.
	OnUsage func(username string, bytes int64)
	Logger  *slog.Logger
	// OnState is told when the subscription is up (true) or lost (false).
	OnState func(up bool)
}

// Run subscribes and resubscribes until ctx ends.
func (r *Reader) Run(ctx context.Context) {
	log := r.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	wait := time.Second
	for ctx.Err() == nil {
		start := time.Now()
		err := r.once(ctx)
		if r.OnState != nil {
			r.OnState(false)
		}
		if ctx.Err() != nil {
			return
		}
		log.Warn("TURN usage feed lost; TURN bytes are not counted until it is back", "addr", r.Addr, "err", err)
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}
		wait = min(wait*2, 30*time.Second)
	}
}

func (r *Reader) once(ctx context.Context) error {
	d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	c, err := d.DialContext(ctx, "tcp", r.Addr)
	if err != nil {
		return err
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	br := bufio.NewReader(c)
	if r.Password != "" {
		if _, err := c.Write(command("AUTH", r.Password)); err != nil {
			return err
		}
		v, err := readValue(br)
		if err != nil {
			return err
		}
		if s, ok := v.(string); !ok || s != "OK" {
			return errors.New("redis: AUTH refused")
		}
	}
	if _, err := c.Write(command(append([]string{"PSUBSCRIBE"}, Patterns...)...)); err != nil {
		return err
	}
	for i := 0; i < len(Patterns); i++ {
		v, err := readValue(br)
		if err != nil {
			return err
		}
		if a, ok := v.([]any); !ok || len(a) < 1 || a[0] != "psubscribe" {
			if e, ok := v.(error); ok {
				return e
			}
			return errors.New("redis: PSUBSCRIBE refused")
		}
	}
	if r.OnState != nil {
		r.OnState(true)
	}
	for {
		v, err := readValue(br)
		if err != nil {
			return err
		}
		a, ok := v.([]any)
		if !ok || len(a) != 4 || a[0] != "pmessage" {
			continue
		}
		ch, _ := a[2].(string)
		msg, _ := a[3].(string)
		user, ok := UserOf(ch)
		if !ok {
			continue
		}
		if n := Bytes(msg); n > 0 && r.OnUsage != nil {
			r.OnUsage(user, n)
		}
	}
}

// UserOf returns the username in a .../allocation/<id>/traffic channel.
func UserOf(ch string) (string, bool) {
	p := strings.Split(ch, "/")
	switch {
	case len(p) == 8 && p[0] == "turn" && p[1] == "realm" && p[3] == "user" && p[5] == "allocation" && p[7] == "traffic":
		return p[4], p[4] != ""
	case len(p) == 6 && p[0] == "turn" && p[1] == "user" && p[3] == "allocation" && p[5] == "traffic":
		return p[2], p[2] != ""
	}
	return "", false
}

// Bytes is rcvb + sentb of a "rcvp=.., rcvb=.., sentp=.., sentb=.." payload.
func Bytes(msg string) int64 {
	var n int64
	for _, f := range strings.Split(msg, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(f), "=")
		if !ok || (k != "rcvb" && k != "sentb") {
			continue
		}
		x, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err == nil && x > 0 {
			n += x
		}
	}
	return n
}

func command(args ...string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	return []byte(b.String())
}

const maxBulk = 1 << 20

// readValue reads one RESP2 value: string, int64, error, nil or []any.
func readValue(br *bufio.Reader) (any, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if line == "" {
		return nil, errors.New("redis: empty reply")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return errors.New("redis: " + line[1:]), nil
	case ':':
		return strconv.ParseInt(line[1:], 10, 64)
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil || n > maxBulk {
			return nil, errors.New("redis: bad bulk length")
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(br, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(line[1:])
		if err != nil || n > 1024 {
			return nil, errors.New("redis: bad array length")
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			if out[i], err = readValue(br); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, errors.New("redis: unknown reply type")
}
