# ONVIF fixtures

SOAP 1.2 responses shaped after ONVIF Profile S cameras (media ver10).
Redacted: serials are placeholders and addresses are private.
`{{...}}` placeholders are filled in by the tests (device clock, server port).

| File | Operation |
|---|---|
| `system_date_time.xml` | `GetSystemDateAndTime` (no auth) |
| `device_information.xml` | `GetDeviceInformation` |
| `capabilities.xml` | `GetCapabilities` (Media XAddr reports another IP: the driver must keep using the address it was given) |
| `profiles.xml` | `GetProfiles`: H.265 main with audio and PTZ, H.264 sub, plus a JPEG profile |
| `snapshot_uri.xml` | `GetSnapshotUri` |
| `fault_not_authorized.xml` | SOAP fault `ter:NotAuthorized` (HTTP 400) |
| `fault_action_not_supported.xml` | SOAP fault `ter:ActionNotSupported` |
