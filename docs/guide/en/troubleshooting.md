# Troubleshooting

When you ask for help, use **Help › Copy diagnostics** and paste it into your message, or **Report a problem** to open a GitHub issue with it filled in. Diagnostics carry no IP addresses, serial numbers, names or passwords.

## "The VNVR service is not answering."

The app cannot talk to the VNVR service (`vnvr-core`). Click **Try again** on the message after the steps below.

**Windows**

1. Open **services.msc** and find the **vnvr-core** service. It should be *Running* with startup type *Automatic*. If it is stopped, click *Start*.
2. The service restarts itself 10 seconds after a failure, at most 3 times an hour. If it keeps stopping, look at the log `%LOCALAPPDATA%\VNVR\logs\core.log`.
3. Still not working: restart the computer, or reinstall VNVR (your data is kept).

**macOS**

1. Quit VNVR completely (the VNVR icon in the menu bar › **Quit**) and open it again. The app starts the service and waits up to 20 seconds.
2. Log: `~/Library/Application Support/VNVR/logs/core.log`.

"The VNVR service did not accept this app. Restart the app." means the key between the app and the service does not match: restart the app.

## The Keychain on macOS

The VNVR service keeps device passwords in an encrypted vault in its data folder, sealed with one key stored in your **login Keychain**. The released app is signed by VNVR, so macOS lets it read that key without asking.

If you installed a test build from before December 2026, macOS may ask once whether `vnvr-core` may use confidential information stored in "app.vnvr.core": enter your login password and choose **Allow**. This happens once for each password saved by the old build, which VNVR then moves into the new vault. If you click *Deny*, the device whose password it was cannot connect: open the app again to be asked again, or enter the device's password again.

## Permissions and accounts on Windows

- Device passwords are encrypted with Windows DPAPI, tied to this computer and the VNVR service.
- The VNVR service is tied to **the Windows account that installed it**: only that account can open the app and connect to the service, and clips and pictures go to that account's `Videos\VNVR` folder. If Windows asked for the password of **another administrator account** during setup, the service is tied to that administrator account, and your account may see "This computer is not allowed to do that." or fail to reach the service. Then install again from the account you use (it needs administrator rights).
- The service listens only on this computer (`127.0.0.1` and a named pipe), so Windows Firewall needs no open port for it. Only a Hub accepts connections from the local network; the installer adds the rule for every network type (also when Windows marks the network Public), for computers on the same local network only. If a phone still cannot find the Hub, allow VNVR in your antivirus firewall, if it has one, and put the phone on the same network as the Hub computer, not a guest Wi-Fi or a VPN.

## A camera does not play

Read the message on the tile, or when adding the device:

| Message | What to do |
|---|---|
| **Signal lost** | The camera or channel is offline on the recorder. Check the camera on the recorder. |
| **This device encrypts its video.** | It uses a password of its own for the video. Click **Enter password**. See [Devices that encrypt their video](adding-devices.md#devices-that-encrypt-their-video). |
| **Reconnecting…** | VNVR is retrying on its own; usually an unstable network. |
| **The device sends no video.** | The device did not answer, or closed the video connection, several times in a row: it is overloaded, out of connections, or badly reached over the network. Close other apps that watch it, switch to **SD**, then restart the recorder or camera if that does not help. VNVR keeps trying. |
| Wrong user name or password. | Enter the device account again (remove and add the device again). |
| The device has locked this account. | Wait a few minutes and try again; many devices lock after a few wrong passwords. |
| The device is not taking sign-ins through P2P at the moment. | The password may well be right. Wait a minute without trying again and again, then try once more. If it stays, add the device over the local network when you are on it, or send the report. |
| Cannot connect to the device. | Check the address, the port, and that the computer is on the same network as the device. |
| Only 1 camera of a recorder was found | VNVR could not read the list of channels, because the HTTP port did not answer. Look up the HTTP port in the network settings of the recorder (not port 37777), then open **Edit camera** and enter it in **Port**. A recorder added **through the vendor cloud (P2P)** has no such field: turn off the redirect from HTTP to HTTPS in its network settings, then remove it and add it again. |
| This device is not supported yet. | Try adding it as ONVIF, or by RTSP stream address. |

More things to try:

- Switch to **SD** in the Details panel: the sub stream is much lighter, which helps on a weak network or a slow computer.
- **Settings › Devices › Refresh** reads the channel list again after you change the recorder's configuration.
- A device added through the vendor cloud needs internet on both sides, and P2P still on in the device.
- A camera seen through a Hub: check that the Hub computer is on, and the Hub state on the **Hub** page.

## Compatibility mode

When the video reaches the computer and no way of playing it shows a picture (it cannot be decoded, and converting does not work either), VNVR puts that camera in **compatibility mode**: the processor decodes it and VNVR draws it picture by picture. The tile shows **Compatibility**.

- No sound, about 8 pictures a second, at most 1280 pixels wide, and snapshots have that size too.
- It uses more of the processor, and at most 9 cameras can be shown this way at once.
- A camera that is offline or loses the network is not moved there.
- To choose it yourself: show the camera alone, and in the **Camera** tab choose **JPEG** under **Video decoding**. Choose **Auto** to try normal video again.

## H.265 cameras

There is nothing to install. VNVR picks how to play an H.265 (HEVC) camera:

1. **On the graphics chip** (Windows and macOS): live video keeps the camera's full resolution and the computer has little work.
2. **In the app window:** when the first way does not work, and for playback, while you listen to sound and for cameras of another Hub. If the computer cannot decode H.265, VNVR converts the video to H.264 and the tile shows **H265c**; this uses more of the processor.

VNVR changes to the second way by itself when the first shows no picture. If the picture still has wrong colours, lies outside its tile, stands still or does not appear:

- **All cameras:** turn off **Settings › General › Live wall › Play H.265 with the graphics chip**. It takes effect at once.
- **One camera:** show that camera alone, and in the **Camera** tab choose **H.264** under **Video decoding**. Choose **Auto** to go back to the default.
- **Still no picture:** use **SD** if the sub stream is H.264, or set the camera's main stream to H.264.

To ask for help, press **Copy report** under **Video report** in the **Camera** tab while the problem is there, and send it to the VNVR team.

H.265 clips saved by VNVR open in QuickTime on macOS. To open them in the Windows player, install **HEVC Video Extensions** from the Microsoft Store.

## The scan finds nothing

- The computer and the device must be on the same network (same router/VLAN). The scan does not cross routers into other networks.
- A device that is **Not activated** needs a password first.
- Still nothing: add it by hand with its IP address.
