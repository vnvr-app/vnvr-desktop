# VNVR fork of blackjid/dahua-p2p

Upstream: https://github.com/blackjid/dahua-p2p v0.3.0 (MIT, see LICENSE). `cmd/` and the Dockerfile are left out.

Changes, all marked "VNVR fork" in comments:

- `ptcp/session.go`: `Recv` takes a packet only when its byte offset (`Header.Sent`) is the next one expected. Duplicates and packets after a gap are refused and not delivered; the device's ACK fields are always taken, newest wins. Upstream counted every packet, so one retransmission put the counters and the RTSP byte stream out of step.
- `tunnel/tunnel.go`: unacknowledged outbound packets are kept and retransmitted unchanged after 600 ms; the reader delivers only in-order packets and logs command packets from the device; counters report every 5 s with drop and retransmit counts.

Found with `core/cmd/p2pprobe` on a real NVR.
- `ptcp/session.go`, `tunnel/tunnel.go`: session control packets (PID high word `0x0100`, 11-byte body `0a 00 08 <Recv LE> ...`) are keepalives, not stream data. They are no longer counted; we take their ACK and answer with our own keepalive, also sent with every heartbeat. Counting the device's keepalive put our Recv 11 bytes ahead, after which the device ignored our ACKs and the tunnel stalled (the "0x0a" packet of dh-p2p issue #15). Layout from amithkk/dahua-p2p-rs and observed on a real NVR.
- `dh/relay.go`, `dh/handshake.go`: relay fallback. When hole punching fails (CGNAT, symmetric NAT), the PTCP session the handshake already holds through Dahua's relay agent (used for the sign) becomes the tunnel, so media goes through Dahua's servers. Automatic and silent; `HandshakeResult.Relayed` and Trace say which path won. While the direct path is tried (now 2 punches of 5 s, was 3 of 8 s) the agent session gets control keepalives so the device keeps it. Through the agent we present the sign (0x19) and confirm (0x1B) like the direct path; a missing 0x1A is tolerated (dh-p2p `--relay` and ludufre/dahua-p2p use the session without auth), silence is not. The error wraps `ErrRelayFailed` only when both paths fail, never `ErrAuthenticationFailed`. Protocol from khoanguyen-3fc/dh-p2p, ludufre/dahua-p2p and RendyPakeY/Dahua-P2P-Relay-Tunnel (all MIT); tested with fakes only (`dh/relay_test.go`).
- `dh/handshake.go`: no answer to the channel request of a device with a randsalt is `ErrNoAnswerToLogin` (seen on an IPC-F22-D with no login at all), so the app can name the password.
- `dh/handshake.go`: a 404 to the P2P channel request is `ErrChannelRefused`, so the app can say that the network is not at fault.
- Some IPC-F22-D cameras never answer a channel request that carries the right login, and then ignore all requests for 20 to 30 s; they answer at once without one (measured 26/12/2026). No library change: `core/internal/link/dahuap2p` asks without the login first and sends it only when refused (403) or after two silences.
