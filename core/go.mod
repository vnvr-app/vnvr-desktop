module github.com/vnvr-app/vnvr-desktop/core

go 1.26.12

require (
	filippo.io/age v1.4.0
	filippo.io/edwards25519 v1.2.0
	github.com/AlexxIT/go2rtc v1.11.0
	github.com/Microsoft/go-winio v0.6.4
	github.com/blackjid/dahua-p2p v0.3.0
	github.com/coder/websocket v1.8.16
	github.com/ebitengine/purego v0.11.3
	github.com/pion/datachannel v1.6.4
	github.com/pion/ice/v4 v4.4.10
	github.com/pion/rtp v1.10.6
	github.com/pion/stun/v4 v4.0.1
	github.com/pion/turn/v5 v5.1.4
	github.com/pion/webrtc/v4 v4.2.30
	github.com/wlynxg/anet v0.0.5
	golang.org/x/crypto v0.62.0
	golang.org/x/mobile v0.0.0-20261210021432-8278c22f72ca
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	modernc.org/sqlite v1.64.0
	rsc.io/qr v0.2.0
)

require (
	filippo.io/hpke v0.4.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/pion/dtls/v3 v3.1.16 // indirect
	github.com/pion/interceptor v0.1.53 // indirect
	github.com/pion/logging v0.2.4 // indirect
	github.com/pion/mdns/v2 v2.2.2 // indirect
	github.com/pion/randutil v0.1.0 // indirect
	github.com/pion/rtcp v1.2.21 // indirect
	github.com/pion/sctp v1.12.3 // indirect
	github.com/pion/sdp/v3 v3.0.20 // indirect
	github.com/pion/srtp/v3 v3.1.3 // indirect
	github.com/pion/transport/v5 v5.1.7 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/sigurn/crc16 v0.0.0-20240131213347-83fcde1e29d1 // indirect
	github.com/sigurn/crc8 v0.0.0-20220107193325-2243fe600f9f // indirect
	golang.org/x/mod v0.44.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/time v0.16.0 // indirect
	golang.org/x/tools v0.54.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

// VNVR fork of the Dahua P2P library: in-order delivery and retransmission
// in PTCP (see third_party/dahua-p2p/VNVR.md).
replace github.com/blackjid/dahua-p2p => ./third_party/dahua-p2p
