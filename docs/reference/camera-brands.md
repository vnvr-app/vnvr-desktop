**English** · [Tiếng Việt](camera-brands.vi.md)

# Camera brands: local connection settings

Availability of RTSP/ONVIF depends on the model and firmware. In the app: *Add device › Manual › Brand* (`LAN_BRANDS` in `ui/src/lib/device-form.ts`).

| Brand | Driver / port in VNVR | Main / sub stream path | User | Password | Turn on first |
|---|---|---|---|---|---|
| Dahua / KBVision | Dahua | `/cam/realmonitor?channel=1&subtype=0` / `subtype=1` | admin | set at first setup | — |
| Imou | Dahua (falls back to ONVIF) | as Dahua | admin | safety code on the label, or set in the phone app | RTSP/ONVIF in the phone app |
| Hikvision / HiLook | Hikvision | `/Streaming/Channels/101` / `102` | admin | set at activation | — |
| EZVIZ | RTSP `rtsp://<ip>:554/Streaming/Channels/101` (ONVIF on some models) | `/Streaming/Channels/101` / `102` | admin | 6-letter code on the label | RTSP on, video encryption off |
| XMeye / iCSee | ONVIF, 8899 | `/user=U_password=P_channel=1_stream=0.sdp` / `stream=1` | admin | device password (may ship empty) | — |
| Yoosee | RTSP `rtsp://<ip>:554/onvif1` | `/onvif1` / `/onvif2` | admin | RTSP password set in the app | RTSP |
| TP-Link Tapo | ONVIF, 2020 | `/stream1` / `/stream2` | camera account | camera account | create a camera account; no battery models |
| Tuya / Smart Life | RTSP `rtsp://<ip>:554/live/ch00_0` | model dependent | admin | set in the app | ONVIF/RTSP switch, if present |
| Xiaomi | none | — | — | — | no local stream with stock firmware |

A scanned model starting with `CS-` is treated as EZVIZ: these cameras answer Hikvision's SADP. EZVIZ lists ONVIF support only for some models and firmware versions ([FAQ](https://support.ezviz.com/faq/article/Whether-EZVIZ-devices-support-ONVIF-protocol)).

## Discovery ports

LAN scan port check: 37777 (Dahua, Imou, KBVision), 8000 (Hikvision, HiLook, EZVIZ), 34567 (XMeye), 2020 (Tapo). A new brand: add an entry to `LAN_BRANDS`, its hint to `ui/locales/vi.json`, and a service port to `servicePorts` in `core/internal/discovery/portscan.go`.
