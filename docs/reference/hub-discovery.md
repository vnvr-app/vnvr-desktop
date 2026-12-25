**English** · [Tiếng Việt](hub-discovery.vi.md)

# Hub discovery and direct connection

A Hub announces itself only in the Hub role with `hub.discoverable` on (default). Code: `core/internal/hub/{mdns,announce,direct}`, `core/internal/discovery/vnvr.go`.

## mDNS (UDP 5353)

- Service `_vnvr._tcp.local.`, IPv4 only, on private or link-local interfaces.
- Instance name: Hub name plus 6 characters of `hub_id`. Host: `vnvr-<8 characters of hub_id>.local.`
- SRV port: the direct signaling port.
- TXT: `v=1`, `id=<hub_id>`, `role=hub`. TXT is not trusted until a signature or the TLS pin is checked.
- TTL: 120 s host records, 4500 s others, 10 s for legacy unicast answers, 0 on shutdown.

## Signed probe (UDP 47321)

For networks that block multicast. The Client broadcasts to each interface's subnet broadcast address.

```
query  (exactly 256 bytes): "VNVR?" | ver=1 (1) | nonce (16) | zero padding
answer (≤ 256 bytes):       "VNVR!" | ver=1 (1) | len (2, big-endian) | body (JSON) | signature (64)
body = {"v":1,"id":"<hub_id>","pk":"<B64>","n":"<name>","port":<port>,"hs":true?}
signature = Ed25519(hub_key, "vnvr-disc-v1\n" ‖ nonce ‖ body)
```

- The Hub answers private, link-local and loopback sources only, at most 10 answers/s in total and 2/s per IP.
- The Client checks `id == ID(pk)` and the signature over its own nonce; for a paired Hub `pk` must match.

## Scan results

`discovery.scan` returns `Found {via: "vnvr", host, port, hub: {id, name, verified, pk?, hs?}}`. `verified` is false for an mDNS-only result. Finding a Hub does not pair it: a [pairing link](hub-protocol.md#pairing-link) is still needed.

## Direct signaling

`wss://<address>:<port>/v1/ws` on the Hub.

- One TCP port, chosen at random the first time and kept in `hub.direct.port`; a new one if taken. Private IPv4 addresses only; public sources are refused. Addresses are re-read every 10 s.
- TLS 1.3, self-signed certificate with the Hub key; the Client pins `pk`.
- Messages: the [Relay](hub-protocol.md#relay-websocket) subset `challenge`, `client`, `ready`, `signal`, `error`. No `ice`: host candidates only.
- Limits: 30 signal messages/min per IP, 8 connections per IP, 32 in total, 60 s per connection.
- `relayMode: "lan"`: the Hub does not use a Relay and accepts only direct sessions.

**Client order:** direct addresses come from the grant (`direct`), the last `hello` (`direct`) and a parallel discovery; at most 8. The Client waits 1.5 s for `ready` and 10 s for the session, then uses the Relay. A refusal by the Hub itself is reported without retrying through the Relay.

## Windows Firewall

The installer adds inbound TCP and UDP rules for `vnvr-core.exe`, Private profile and local subnet only; uninstall removes them.
