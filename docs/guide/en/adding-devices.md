# Adding devices

Open **Add device** from setup, from an empty page, from the **+** on the device list of the Live page, or from **Settings › Devices**. It has three tabs.

Adding a **recorder (NVR)** brings in all of its channels at once. Single cameras are added the same way.

## Scan network

VNVR looks for devices on the networks this computer is connected to, for about 3 seconds, in several ways: ONVIF, the Hikvision and Dahua discovery protocols, and a check of well-known ports for devices that do not answer multicast. **Nothing is sent outside your network.**

Each device found shows its model, vendor, IP address, MAC address and how it was found. Click **Select** to move to the manual tab with the address filled in, then enter the password.

- **Not activated**: the device is still in factory state, with no password. Set a password on it first (through its web page or the vendor's tool), then scan again.
- **Added**: the device is already in VNVR.
- Nothing found: check that the computer and the device are on the same network, or add it by hand.

## Enter manually (IP or RTSP)

| Field | Notes |
|---|---|
| **Type** | **Detect automatically**, Hikvision, Dahua, ONVIF or **RTSP stream address** |
| **IP address or host name** | for example `192.168.1.64` |
| **Port** | leave empty for the default |
| **User name**, **Password** | the account on the device (`admin` is filled in) |
| **Name (optional)** | the name shown in VNVR |

For an **RTSP stream address**, paste the `rtsp://…` address. If it contains a user name and password, VNVR moves them into the fields below so the password is not kept in the address. Playback of the recorder's recordings works with Hikvision and Dahua devices; PTZ control with Hikvision, Dahua and ONVIF. A device added by RTSP address only plays live, and can still be recorded on this computer.

**Security:** VNVR talks to the device directly on your local network. Video does not go to the internet, and the device needs no open port and no P2P.

## Via vendor cloud (serial)

Use this when the recorder is **not on this network** but has the **vendor P2P** turned on, that is, you can already watch it with the vendor's phone app. Available now: **Dahua / KBVision through P2P, by serial number**.

Enter the **Serial number** (on the device label, or in its menu under system info), the **User name** and the **Password**.

**Security:** a device with P2P turned on stays connected to the vendor's servers and can be reached from the internet with its serial number and password. VNVR uses that same connection: the vendor servers only help the two sides find each other, and video goes straight from the device to this computer. This is your choice; VNVR does not force you to turn it off. If you want the device to stay off the internet, turn off P2P on the device and use the [VNVR Hub](hub.md) to watch remotely instead.

## Where passwords are kept

Whichever way you add a device, its password is encrypted by the VNVR service and kept **on this computer** (DPAPI on Windows, the Keychain on macOS). It is not sent to VNVR or anyone else, not even when you use the Hub or the vendor cloud.

## Managing devices

**Settings › Devices** lists the devices of this computer:

- **Refresh**: reads the channel list and device details again.
- **Remove**: its cameras leave the live wall. You can add it again later.

Devices of another Hub (when this computer is a client) show "Via …" and are not managed here (see [Hub](hub.md)).
