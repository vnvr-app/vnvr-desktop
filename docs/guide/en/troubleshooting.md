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
- The service listens only on this computer (`127.0.0.1` and a named pipe), so Windows Firewall needs no open port for it. Only a Hub accepts connections from the local network; the installer adds the rule for private networks.

## A camera does not play

Read the message on the tile, or when adding the device:

| Message | What to do |
|---|---|
| **Signal lost** | The camera or channel is offline on the recorder. Check the camera on the recorder. |
| **Reconnecting…** | VNVR is retrying on its own; usually an unstable network. |
| Wrong user name or password. | Enter the device account again (remove and add the device again). |
| The device has locked this account. | Wait a few minutes and try again; many devices lock after a few wrong passwords. |
| Cannot connect to the device. | Check the address, the port, and that the computer is on the same network as the device. |
| This device is not supported yet. | Try adding it as ONVIF, or by RTSP stream address. |

More things to try:

- Switch to **SD** in the Details panel: the sub stream is much lighter, which helps on a weak network or a slow computer.
- **Settings › Devices › Refresh** reads the channel list again after you change the recorder's configuration.
- A device added through the vendor cloud needs internet on both sides, and P2P still on in the device.
- A camera seen through a Hub: check that the Hub computer is on, and the Hub state on the **Hub** page.

## H.265 cameras

VNVR plays H.265 (HEVC) as it comes, without re-encoding, so it needs the operating system's H.265 decoder:

- **macOS**: built in.
- **Windows**: the app uses Windows' decoder. If H.265 cameras show black or keep reconnecting while H.264 cameras play, install **HEVC Video Extensions** from the Microsoft Store (a GPU with HEVC decoding makes it lighter), or set the camera's main stream to H.264, or use **SD** if the sub stream is H.264.

H.265 clips saved by VNVR open in QuickTime on macOS; on Windows the Windows player also needs HEVC Video Extensions.

## The scan finds nothing

- The computer and the device must be on the same network (same router/VLAN). The scan does not cross routers into other networks.
- A device that is **Not activated** needs a password first.
- Still nothing: add it by hand with its IP address.
