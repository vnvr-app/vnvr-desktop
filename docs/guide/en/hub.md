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
   - **Owner**: like an operator, and can also list and remove paired devices.
2. Click **Create link**. VNVR shows the pairing link and a QR code. The link works once and expires after a few minutes.
3. On the other computer: **Hub › Connect to another Hub**, paste the link. It shows a code.
4. On the Hub: check the code is exactly the one on the other computer and click **Codes match, accept**. If the codes differ, someone else has the link: click **Reject**.

## Managing on the Hub

- **Paired devices**: online state, last seen, access and cameras. **Edit** access applies at once (cameras it may no longer see stop playing). **Revoke** disconnects it at once and keeps it out until it is paired anew.
- **Watching now**: who is watching through the Hub, and how (on the LAN, direct, or through the relay). **Disconnect** stops their video now; the device stays paired.
- Tiles watched remotely show a **Viewed remotely** badge.
- **Turn off Hub**: everyone watching is disconnected and paired devices cannot connect until you turn it on again; they stay paired.

## On the client

Once paired, the Hub's cameras appear in the device list as "Via <Hub name>", and play in Live, Events, and Playback when the access allows. Camera passwords stay on the Hub computer only.

**Forget this Hub** to unpair: its cameras leave this computer, and watching again needs a new pairing link.
