# Dahua / KBVision CGI fixtures

Shaped after Dahua HTTP API v2/v3 responses (text `key=value`, CRLF line
endings). Redacted: serials are placeholders; no real device produced these
exact bytes.

| File | Endpoint | Notes |
|---|---|---|
| `nvr_systeminfo.txt` | `magicBox.cgi?action=getSystemInfo` | |
| `nvr_devicetype.txt` | `magicBox.cgi?action=getDeviceType` | |
| `nvr_softwareversion.txt` | `magicBox.cgi?action=getSoftwareVersion` | |
| `nvr_maxremoteinput.txt` | `magicBox.cgi?action=getProductDefinition&name=MaxRemoteInputChannels` | 8 channels |
| `nvr_channeltitle.txt` | `configManager.cgi?action=getConfig&name=ChannelTitle` | |
| `nvr_camerastate.txt` | `LogicDeviceManager.cgi?action=getCameraState&uniqueChannels[0]=-1` | channel 3 and 5–8 not connected. Format and values unverified on real firmware |
| `nvr_encode.txt` | `configManager.cgi?action=getConfig&name=Encode` | channel 1 H.265 main |
| `ipc_*.txt` | same endpoints on a camera | |
| `bad_request.txt` | unsupported CGI (HTTP 400) | |
| `locked.txt` | 401 body when the account is locked | Wording unverified on real firmware |
| `events_attach.txt` | `eventManager.cgi?action=attach&codes=[All]&heartbeat=5` | multipart stream: heartbeats, motion ch1, line crossing ch3 with `data={...}`, video loss ch6, local alarm pulse, and bookkeeping codes (NewFile, TimeChange) that are skipped. Unverified on real firmware |

### Security check (v0.4)

Shaped after the Dahua HTTP API `configManager.cgi` "UPnP" and "T2UServer" tables. No real device produced these bytes; no addresses inside. Unverified on real firmware: the `T2UServer` key names (Easy4IP P2P), and whether `netApp.cgi?action=getUPnPStatus` exists and how `PortMapStatus[i]` is indexed. Write calls (`setConfig`) were tested only against these fixtures.

| File | Endpoint | Notes |
|---|---|---|
| `sec_upnp_on.txt` | `configManager.cgi?action=getConfig&name=UPnP` | UPnP on; HTTP 8080→80 and RTSP 554 enabled, TCP 37777 disabled |
| `sec_upnp_off.txt` | same | UPnP off |
| `sec_upnp_status.txt` | `netApp.cgi?action=getUPnPStatus` | first mapping accepted by the router, second failed |
| `sec_t2userver_on.txt` / `_off.txt` | `configManager.cgi?action=getConfig&name=T2UServer` | Easy4IP P2P on / off |
| `sec_setconfig_ok.txt` | `configManager.cgi?action=setConfig&…=false` | |
