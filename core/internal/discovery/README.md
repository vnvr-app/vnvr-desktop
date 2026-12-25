# discovery

Finds cameras and recorders on the local network. `Scan(ctx, Options)` runs
every `Scanner` on every suitable interface in parallel until the timeout,
then merges duplicates.

| Scanner | Sends to | Answers arrive | Reports |
|---|---|---|---|
| `onvif` (WS-Discovery) | 239.255.255.250:3702 | unicast to our socket | host, port (from XAddrs), model (`hardware` scope), MAC (`MAC` scope, if any), vendor guessed from `name`/`hardware` scopes |
| `sadp` (Hikvision) | 239.255.255.250:37020 | multicast to 239.255.255.250:37020 | host, HTTP port, model, serial, MAC, activated |
| `dhip` (Dahua) | 239.255.255.251:37810 and the subnet broadcast address :37810 | multicast to 239.255.255.251:37810 or unicast | host, HTTP port, model, serial, MAC |

## Network rules

- Multicast probes go only to link-local multicast groups (with `IP_MULTICAST_TTL` 1)
  and to the interface's own directed broadcast address (e.g.
  192.168.1.255). Never a unicast address, never 255.255.255.255 (macOS
  sends that out of the primary interface whatever socket it comes from).
- Nothing sent contains credentials.
- Each interface gets its own sender socket, bound to that interface's IPv4
  address, with `IP_MULTICAST_IF` set to it (`sockopt_unix.go`,
  `sockopt_windows.go`): binding alone does not pick the outgoing interface
  for multicast on macOS. Multicast loopback is off, so we do not hear our
  own probes.
- SADP and DHIP answers come back on a multicast group. Those are heard with
  `net.ListenMulticastUDP`, which sets `SO_REUSEADDR` (plus `SO_REUSEPORT` on
  BSD/macOS), so the scan works even when Hikvision SADP Tool or Dahua
  ConfigTool holds the same port. On Unix it binds the group address; on
  Windows the wildcard address. If the port still cannot be opened, the
  sender socket hears any unicast answers.
- Multicast answers from a device on another subnet (a factory-new
  Hikvision camera on 192.168.1.64, say) can reach several cards. Merging
  keeps one record and prefers the interface whose subnet contains the
  device.

## Interface selection

Kept: up, not loopback, not point-to-point, multicast or broadcast capable,
with an IPv4 address (a non-link-local one preferred), and not a known
virtual adapter by name (VPN tunnels, Docker/VM bridges, Apple `awdl`/`llw`/
`ap1`, Windows `vEthernet`, VirtualBox, VMware, Wi-Fi Direct, …).
`Options.Interfaces` limits the scan to named cards and skips the virtual
filter for them.

## Merging

Records with the same IP or the same MAC (transitively) are one device. The
richest record (most of MAC/model/serial/port/activated; a vendor protocol
beats ONVIF at equal detail) is the base and its `via`, `port` and `vendor`
win; empty fields are filled from the others.

## Packet formats

- WS-Discovery Probe / ProbeMatches.
- DHIP `DHDiscover.search` / `client.notifyDevInfo`. The low two bits of `Init`: 1 = not set up, 2 = set up; reported as `activated`. Older Dahua firmware may answer only through ONVIF; the DVRIP search on UDP 5050 is not implemented.
- Hikvision SADP XML inquiry / ProbeMatch (`DeviceDescription`, `DeviceSN`, `MAC`, `HttpPort`, `Activated`). The raw-Ethernet SADP (ethertype 0x8033) is not implemented.
- Fixtures in `testdata/` are redacted or synthesised; MAC addresses are from the documentation range 00:00:5e:00:53:xx.

## Platform notes

- **macOS** asks for *Local Network* permission the first time a process
  sends multicast; until it is granted, probes get no answers. The `.app`
  needs `NSLocalNetworkUsageDescription` in `Info.plist`.
- **Windows Firewall** lets unicast answers to our own probes through, but
  SADP/DHIP answers sent to a multicast group are new inbound traffic and
  need an inbound UDP rule for `vnvr-core`, limited to the local subnet on
  private networks.

## Live test

```bash
VNVR_DISCOVERY_LIVE=1 go test -run TestLiveScan -v ./internal/discovery/
```

`VNVR_DISCOVERY_IFACES=en0,en7` limits it to some cards. It sends real
probes on the LAN and prints what answers; it is skipped otherwise.

## Port check

`PortScanner` finds recorders that do not answer multicast discovery: it tries a bare TCP connect (no data, no credentials) to each vendor's service port (37777 Dahua, 8000 Hikvision, 34567 XMeye, 2020 Tapo) on every other address of the interface's own private /24, 128 at a time with a 400 ms timeout. Public networks are never scanned. Results merge with the multicast ones by address; multicast answers carry the model and MAC, so they win.

## Tools scan (`ScanHosts`)

The Tools page wants everything on the LAN, not
only cameras. `ScanHosts` runs `Scan` with `SSDPScanner` added (UPnP
M-SEARCH to 239.255.255.250:1900), and at the same time a TCP connect to
`CommonPorts` (80, 443, 554, 8080, 22, 53, 445, 3389, 9100, 62078) on each
interface's private /24; a refused connection also proves the host is there.
It then reads the neighbour table, which those connects have just filled
(macOS/BSD routing socket, Linux `/proc/net/arp`, Windows `GetIpNetTable`;
read only). Rows are merged by IP, named by reverse DNS (1.5 s budget) and
classified (`classify`): vendor protocols → camera or recorder (by model),
62078 → phone, 53 or a miniupnpd/IGD SSDP server → router, 9100 → printer,
3389/445 → computer, 554 alone → camera.

On macOS the neighbour table is only visible to a program with Local Network
access: a `go test` binary sees none, the app does.
