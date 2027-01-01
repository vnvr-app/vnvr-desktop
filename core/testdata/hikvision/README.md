# Hikvision ISAPI fixtures

Shaped after ISAPI responses from NVR and IP camera firmware (V4.x / V5.x).
Redacted: serials, MAC addresses and names are placeholders; no real device
produced these exact bytes.

| File | Endpoint | Notes |
|---|---|---|
| `nvr_deviceInfo.xml` | `GET /ISAPI/System/deviceInfo` | 8-channel NVR |
| `nvr_inputproxy_channels.xml` | `GET /ISAPI/ContentMgmt/InputProxy/channels` | 4 IP channels added |
| `nvr_inputproxy_status.xml` | `GET /ISAPI/ContentMgmt/InputProxy/channels/status` | channel 3 offline |
| `nvr_streaming_channels.xml` | `GET /ISAPI/Streaming/channels` | channel 1 and 4 main are H.265 |
| `dvr_inputproxy_channels.xml` | `GET /ISAPI/ContentMgmt/InputProxy/channels` | Turbo HD DVR: empty list, HTTP 200 |
| `dvr_video_inputs.xml` | `GET /ISAPI/System/Video/inputs/channels` | analog inputs; channel 2 has no signal, channel 4 is disabled. `resDesc` uses the DVR strings `1080P25 Lite` and `PAL` |
| `ipc_deviceInfo.xml` | `GET /ISAPI/System/deviceInfo` | camera |
| `ipc_video_inputs.xml` | `GET /ISAPI/System/Video/inputs/channels` | |
| `ipc_streaming_channels.xml` | `GET /ISAPI/Streaming/channels` | H.265 main, H.264 sub |
| `notsupport.xml` | any unsupported URL (HTTP 403) | `subStatusCode=notSupport` |
| `locked_usercheck.xml` | any URL (HTTP 401) when the account is locked | Unverified on real firmware |
| `alertstream.txt` | `GET /ISAPI/Event/notification/alertStream` | multipart stream: videoloss inactive heartbeats, VMD ch2 active twice then inactive, linedetection on dynChannelID 3, and a JPEG part that is skipped. Unverified on real firmware |

### Security check (v0.4)

Shaped after ISAPI `System/Network/EZVIZ` (Hik-Connect P2P) and `System/Network/UPnP`. No real device produced these bytes; the verification code and server name are placeholders. Unverified on real firmware: the shape of `/ISAPI/System/Network/UPnP/ports/status` (the parser takes any list of elements with `internalPort`/`externalPort`). PUT calls were tested only against these fixtures.

| File | Endpoint | Notes |
|---|---|---|
| `sec_ezviz_on.xml` / `_off.xml` | `GET /ISAPI/System/Network/EZVIZ` | Hik-Connect on / off |
| `sec_upnp_on.xml` / `_off.xml` | `GET /ISAPI/System/Network/UPnP` | |
| `sec_upnp_ports_status.xml` | `GET /ISAPI/System/Network/UPnP/ports/status` | HTTP 8080→80 and server 8000 mapped, RTSP failed |
| `sec_put_ok.xml` | `PUT` of either document | `statusCode` 1 |
