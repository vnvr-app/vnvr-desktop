# Remote access with the Hub

The Hub lets other computers watch this computer's cameras from anywhere, with **no port opened on the router, no VPN, and the cameras and recorders still off the internet**.

Each computer has a role, shown in the top bar:

| Role | Meaning |
|---|---|
| **Standalone** (default) | Only views cameras on its own network. No remote connection at all. |
| **Hub** | Lets paired devices view this computer's cameras remotely. |
| **Client** | Views the cameras of another Hub. |

A computer cannot be a Hub and a client at once: turning on Hub stops viewing the other Hub, and the other way round.

## Turning on Hub

On the computer with the cameras (in the shop, the warehouse…): **Hub › This computer's Hub › Turn on Hub**.

The **relay** is the server that helps devices find the Hub. Pick one:

- **VNVR Cloud**: the relay run by VNVR, `wss://relay.vnvr.app`. Reachable from anywhere.
- **Self-hosted**: your own relay, at a `wss://…` address (how to set one up: `relay/README.md` in the source).
- **LAN only**: no relay is used. Paired devices connect only on the same network, also when the internet is down.

Whichever you pick, a device on the same network as the Hub always tries to connect to it directly first, so viewing at home keeps working when the internet is down.

**How the video travels:** the Hub keeps **one outgoing connection** to the relay. When both networks allow it, video goes directly between the two computers; otherwise it goes through the relay. Either way it is end-to-end encrypted: the relay cannot see the video and never learns camera passwords.

Set a **Hub name** to recognise it on paired computers. For the Hub to be always available, its computer must stay on and online.

## Pairing a computer

For the first pairing, **both computers must be on the same network**. After that the paired computer can watch from anywhere.

1. On the Hub: **Pair a device**. Choose its access and the cameras it may see:
   - **Viewer**: live view and events only.
   - **Operator**: live view, playback, events, PTZ and talking through cameras.
   - **Owner**: like an operator, can list and remove paired devices, and can add, change and remove the Hub's cameras and recorders from afar (it must be allowed to see **all cameras**). Give it only to someone you fully trust.
2. Click **Create link**. VNVR shows the pairing link and a QR code. The link works once and expires after a few minutes.
3. On the other computer: **Hub › Connect to another Hub**, paste the link. It shows a code.
4. On the Hub: check the code is exactly the one on the other computer and click **Codes match, accept**. If the codes differ, someone else has the link: click **Reject**.

## Managing on the Hub

- **Paired devices**: online state, last seen, access and cameras. **Edit** access applies at once (cameras it may no longer see stop playing). **Revoke** disconnects it at once and keeps it out until it is paired anew.
- **Watching now**: who is watching through the Hub, and how (on the LAN, direct, or through the relay). **Disconnect** stops their video now; the device stays paired.
- Tiles watched remotely show a **Viewed remotely** badge.
- **Turn off Hub**: everyone watching is disconnected and paired devices cannot connect until you turn it on again; they stay paired.

## Using your own TURN server

Optional. When two devices cannot connect directly, their video goes through a TURN server, normally the relay's. With your own **Cloudflare TURN** key it goes through your Cloudflare account and uses none of the monthly HD remote viewing. You need no domain and no server. Devices still find the Hub through the relay, so this does nothing with **LAN only**.

1. In the Cloudflare dashboard, open **Realtime › TURN Server** and create a key. Copy the **Key ID** and the **API token**; the token is shown only once.
2. On the Hub computer: **Hub › Your own TURN server › Add a Cloudflare TURN key**, paste both and click **Check and save**. VNVR tries the key with Cloudflare before saving it.

Good to know first:

- **Cost**: Cloudflare gives 1,000 GB a month free, then charges your account about $0.05 per GB. An hour of HD video is about 2 GB. VNVR cannot see or cap this usage.
- **Privacy**: video stays encrypted end to end. Cloudflare sees the IP addresses of the devices, when they connect and how much they send.
- **The key**: the API token stays on the Hub computer. Paired devices get only temporary credentials that last 24 hours; revoking a device does not end them sooner.
- **Version**: the viewing device also needs a VNVR version with this feature. Older ones keep using the relay's TURN server.

If Cloudflare refuses the key or does not answer, VNVR goes back to the relay's TURN server and says so in this section. **Remove** deletes the key from the Hub computer; delete it in Cloudflare too if you no longer need it.

## Managing the Hub's cameras from a phone

A phone with the **Owner** role that may see all cameras can add, change and remove the Hub's devices from anywhere, on any network. The Hub does the scanning and signs in; passwords are saved on the Hub, not on the phone.

On the phone, open **Settings**, tap the Hub and scroll down to **Devices on the Hub**.

1. **Edit**: change or remove a device.
2. **Add device to the Hub**.

### Adding a device

1. Tap **Scan**: the Hub looks for devices on its network.
2. Tap a device to fill in its address. If it is not listed, type the **Address** (as seen from the Hub), or choose **Dahua P2P** and enter the serial number.

3. Enter the device's **Username** and **Password**.
4. Tap **Add device** and confirm. Too many wrong tries can lock the login on the device.

### Changing or removing

Empty fields keep what the Hub has. Changing the **Address** asks for the password again.

1. **Save** the changes.
2. **Remove device**: deletes the device, its cameras and the saved login from the Hub, for everyone.

To use the phone itself as a camera of the Hub, see [Use a phone as a camera](phone-camera.md).

## Managing the Hub's devices from another computer

A paired computer with the **Owner** role that may see all cameras can add, change and remove the Hub's devices too, from anywhere. The Hub does the scanning and signs in; passwords are saved on the Hub, not on this computer.

Open **Hub › Connect to another Hub** and scroll down to **Devices on the Hub**.

### Adding a device

1. Click **Add device to the Hub**. At **Add to**, check that **Hub \<name>** is chosen:
   - **Hub \<name>**: the device goes on the Hub. Everyone who may see all cameras of the Hub sees the new ones.
   - **This computer**: only this computer gets the device; the Hub and those who view it do not see it.
2. The Hub scans its own network. Choose a device, or tick several to add them with one login. If it is not listed, use **Enter manually** with the address as seen from the Hub, or the **Via vendor cloud (P2P)** tab.
3. Enter the device's username and password, then confirm. Too many wrong tries can lock the login on the device.

### Changing or removing

Click the settings button of a Hub's device, on the Hub page or in the device list:

- **Edit on the Hub**: empty fields keep what the Hub has. Changing the address asks for the password again.
- **Remove from the Hub**: deletes the device, its cameras and the saved login from the Hub, for everyone. This cannot be undone.

### When the actions are not there

VNVR says why in their place:

- **Your access is not Owner, or covers only some cameras**: change it on the Hub, under **Paired devices**.
- **The Hub is not connected**: wait until it is online.
- **The Hub runs an older VNVR**: update VNVR on the Hub.

Groups, sharing a computer's webcam and changing a device's own IP address are done on the Hub computer itself.

## On the client

Once paired, the Hub's cameras appear in the device list as "Via \<Hub name>", and play in Live, Events, and Playback when the access allows. Camera passwords stay on the Hub computer only.

**Forget this Hub** to unpair: its cameras leave this computer, and watching again needs a new pairing link.
