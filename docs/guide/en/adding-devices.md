# Adding devices

Open **Add device** from setup, from an empty page, from the **+** on the device list of the Live page, or from **Settings › Devices**. It has five tabs.

Adding a **recorder (NVR)** brings in all of its channels at once. Single cameras are added the same way.

## Scan network

VNVR looks for devices on the networks this computer is connected to, for about 3 seconds, in several ways: ONVIF, the Hikvision and Dahua discovery protocols, and a check of well-known ports for devices that do not answer multicast. **Nothing is sent outside your network.**

Each device found shows its model, vendor, IP address, MAC address and how it was found. Click **Select** to move to the manual tab with the address filled in, then enter the password.

- **Not activated**: the device is still in factory state, with no password. Set a password on it first (through its web page or the vendor's tool), then scan again.
- **Added**: the device is already in VNVR.
- Nothing found: check that the computer and the device are on the same network, or add it by hand.

When adding several devices at once, the login window does not close on a click outside or on Esc; close it with ✕ or its own button. If devices are still being added, VNVR asks before stopping.

## Enter manually (IP or RTSP)

| Field | Notes |
|---|---|
| **Type** | **Detect automatically**, Hikvision, Dahua, ONVIF or **RTSP stream address** |
| **IP address or host name** | for example `192.168.1.64` |
| **Port** | the HTTP port of the device; empty means 80. When a Dahua or KBVision recorder uses another one, VNVR asks the recorder for it, on the local network |
| **User name**, **Password** | the account on the device (`admin` is filled in) |
| **Name (optional)** | the name shown in VNVR |

For an **RTSP stream address**, paste the `rtsp://…` address. If it contains a user name and password, VNVR moves them into the fields below so the password is not kept in the address. Playback of the recorder's recordings works with Hikvision and Dahua devices; PTZ control with Hikvision, Dahua and ONVIF. A device added by RTSP address only plays live, and can still be recorded on this computer.

**Security:** VNVR talks to the device directly on your local network. Video does not go to the internet, and the device needs no open port and no P2P.

## EZVIZ cameras

EZVIZ cameras **usually ship with local network services off**, so turn on RTSP once before adding one to VNVR.

### 1. Turn on RTSP on the camera

- Open the EZVIZ app (or EZVIZ Studio on a computer), go to the camera's local service settings (usually **LAN Live View** › **Local Service Settings**) and turn on **RTSP**. The name and place of this setting vary by model and app version.
- Turn off **video encryption** for the camera.
- Find the 6-letter **verification code** on the camera's label. This is the password, not your EZVIZ account password.

### 2. Select the camera in the scan results

A camera whose model starts with `CS-` is shown as **EZVIZ**. Click **Select**.

### 3. Enter the verification code

VNVR fills in the brand, the type **RTSP stream address** and an address like `rtsp://<camera address>:554/Streaming/Channels/101`. The user name is `admin` and the password is the verification code. Click **Add device**.

Adding by hand without a scan: choose EZVIZ as the **Brand**, then put the camera's address into the stream address.

A camera added by RTSP plays live and can be recorded on this computer, but cannot be moved from VNVR. Some models have ONVIF: change **Type** to ONVIF if EZVIZ [lists your model](https://support.ezviz.com/faq/article/Whether-EZVIZ-devices-support-ONVIF-protocol).

### If it cannot be added

| VNVR says | What to do |
|---|---|
| Cannot connect to the camera | Check that RTSP is on (some users report it switches off again after a firmware update), the camera's address, and that the computer is on the same network. |
| Wrong user name or password | Use `admin` and the verification code. If you changed the encryption password in the EZVIZ app, try that one. |
| The camera has no video stream at this path | Your model uses another path. Check the model's documentation, then change the part after `:554/`. |

## Devices that encrypt their video

Some recorders and cameras encrypt their video with **a password of its own**, different from the login. The most common case is a Hikvision recorder with **Enable Stream Encryption** turned on for Hik-Connect. You do not have to turn it off: just tell VNVR that password.

### When adding the device

Enter the address, user name and password as usual. After the sign-in, if the video turns out to be encrypted, VNVR also asks for the **Stream encryption password**.

Enter it and click **Add device**; VNVR tries it on the device's video at once. If you do not have it yet, click **Enter later**: the device is added, but its cameras show no video until you enter the password.

### Where to find this password

- **Hikvision recorder:** on the recorder's own screen, open **System › Network › Advanced › Platform Access**. The password is next to **Enable Stream Encryption** and is often called the **verification code**. Menu names differ between versions.
- **Other devices:** look where the encryption was turned on, in the menu of the device or in the app of its brand.

### Entering or changing it later

A camera without the password says so on its tile.

Click **Enter password**, or open **Edit device**, fill in **Stream encryption password** and save. VNVR tries the password first; if it does not fit, nothing is saved. Do this again when the password is changed on the device.

### Good to know

- **Older recordings** on the recorder were encrypted when they were made. After you turn the encryption off, playing them still needs the password of that time.
- If the **sound** is encrypted too, VNVR plays the video without sound.
- VNVR recognises this encryption from the video itself, so it also works for devices added by ONVIF or RTSP address, including other brands that use the same kind. For a kind it cannot open, VNVR says so, and you can turn it off on the device.
- Dahua devices do not need this password.

## Via vendor cloud (P2P)

Use this when the recorder is **not on this network** but has the **vendor P2P** turned on, that is, you can already watch it with the vendor's phone app. Available now: **Dahua / KBVision through P2P, by serial number**.

Enter the **Serial number** (on the device label, or in its menu under system info), the **User name** and the **Password**. The password here is the one of **the device itself** (the one you sign in with on the recorder or camera), not the one of your DMSS account or another vendor app.

Adding it for the first time can take up to a minute.

**Security:** a device with P2P turned on stays connected to the vendor's servers and can be reached from the internet with its serial number and password. VNVR uses that same connection: video goes straight from the device to this computer when the two networks allow it, otherwise through the vendor servers. This is your choice; VNVR does not force you to turn it off. If you want the device to stay off the internet, turn off P2P on the device and use the [VNVR Hub](hub.md) to watch remotely instead.

## Webcam/Capture device

Use this when the camera is **plugged into this computer**, not on the network. VNVR takes every device Windows or macOS sees as a camera:

- a built-in or USB webcam;
- a camera with a USB Streaming mode (such as a Sony ZV-E10): turn that mode on in the camera, then connect the USB cable;
- a camera, camcorder or other device with an HDMI output, through an HDMI capture card on USB.

1. Open the **Webcam/Capture device** tab.
2. Choose the device. If you have just plugged it in and it is not listed, click **Look again**.
3. Give it a **Name** if you like.
4. Click **Add device**. If the system asks whether VNVR may use the camera, choose **Allow**.

Once added it works like any other camera: live view, recording, AI, events and remote viewing through the Hub.

Good to know:

- Picture only, **no sound**. The picture is about 1280×720.
- VNVR can watch and record only while the computer is on and awake.
- Everyone who can open this VNVR, including paired phones and computers, can watch it.
- On Windows usually only one program can use a camera at a time. If VNVR says the device is busy, close the meeting or streaming app that is using it.
- For hours of use, plug a camera into power and turn off its auto sleep.
- VNVR Server on Linux cannot use webcams and capture devices yet.

To use a phone, see [Use a phone as a camera](phone-camera.md).

## Add in bulk

Use this when you have many recorders or cameras to add. Type them line by line, import a list from a file, or do both. A list holds up to 500 devices.

### Typing them in

1. Open the **Add in bulk** tab.
2. Enter one device per line. Only the **Address** is required. Press Enter for the next line; a new line takes the user name and type of the line before.
3. Enter the **Password for all**, or a password on each line.
4. Untick the lines you do not want to add yet, then click the add button at the bottom.

### Importing a file

The devices in the file go after the lines you typed. Check and correct them before adding.

**CSV or TXT:** one device per line, in this order: name, address, HTTP port, user name, password, type. Separate them with commas, semicolons or tabs. If the first line has the column names, the columns can be in any order; the one with the HTTP port must be called `httpPort`. For example:

```
name,address,httpPort,username,password,vendor
Warehouse,192.168.1.31,,admin,,dahua
Office,192.168.1.32,8080,admin,,hikvision
```

**Excel:** VNVR does not read `.xlsx` files. In Excel, save the list as **CSV UTF-8**, then choose that file.

**XML:** like the VNVR sample file, or a device list exported from Dahua software. For a file from Dahua software:

- Its passwords are encoded, so VNVR does not read them. Enter the passwords again.
- The port in the file is the device's own port, not the HTTP port. Leave the HTTP port empty for devices on the local network: VNVR finds it. For a device reached over the internet, enter the HTTP port opened on its router.

Passwords in a file you write are plain text: delete the file after the import.

### The result

VNVR adds the devices one after another. If one fails, the reason shows under its line; the others are still added.

When a device refuses the user name or password, VNVR does not send the same login again until you change it, because too many wrong tries can lock the account on the device.

The list is not kept. If you close the window with devices not added yet, VNVR asks first.

## Remove cameras a recorder does not have

Some recorders list cameras that are not there. To take them out of VNVR:

1. In the device list, open the recorder's menu and choose **Choose cameras**.
2. Tick the cameras to remove. **Tick cameras with no signal** picks the channels without a picture; look through them, as a real camera that has lost power is among them.
3. Press **Remove**, read the warning and confirm.

VNVR no longer shows, records or analyses the cameras you removed, and sends no alerts for them. Recordings already on this computer are kept, and nothing changes on the recorder. **Refresh** does not bring them back.

To bring them back, open **Choose cameras** again and press **Bring them back**. This returns every camera removed from that recorder. A recorder keeps at least 2 cameras; to remove them all, remove the device.

## Where passwords are kept

Whichever way you add a device, its password is encrypted by the VNVR service and kept **on this computer** (DPAPI on Windows, the Keychain on macOS). It is not sent to VNVR or anyone else, not even when you use the Hub or the vendor cloud.

## Managing devices

**Settings › Devices** lists the devices of this computer:

- **Refresh**: reads the channel list and device details again.
- **Turn off events** / **Turn on events**: stops or resumes the events the device itself reports. See [Turn off the events of a device](events-and-ai.md).
- **Remove**: its cameras leave the live wall. You can add it again later.

Devices of another Hub (when this computer is a client) show "Via …". An Owner who may see all cameras can add, change and remove them on the Hub from here (see [Hub](hub.md)).
