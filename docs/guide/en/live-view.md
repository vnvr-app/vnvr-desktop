# Live view and shortcuts

The **Live** page has the device list on the left and the live wall beside it. When you show one camera alone, its details sit under the picture, in tabs.

## The live wall

- **Layout:** 1, 4, 9 or 16 tiles, chosen in the top bar (or Alt+1 … Alt+4).
- **Pages:** with more cameras than tiles, use the arrows in the toolbar, Page Up / Page Down, or ← / →.
- **Auto-tour:** turn on the switch and pick every 10, 20, 30 or 60 seconds.
- **Cameras per row:** **Pages** (the default), or 2, 3 or 4 cameras per row to see every camera on one scrolling page.
- **Arranging:** drag a camera from the device list onto a tile, or drag one tile to another place; the other cameras make room. Hold Alt while dropping to replace the camera instead.
- **Info:** the switch in the toolbar shows the number, name, stream, bitrate, LIVE and the H264c and H265c labels over each picture. It is off by default.
- **Pin to the top:** pinned cameras come first and stay on screen while scrolling; one row at most.
- **Single view:** double-click a tile or press Enter; double-click again or press Esc to go back to the grid. **Full screen:** F.
- **Zoom into detail (up to 10×):** hold Ctrl (⌘ on a Mac) and scroll where you want to look, or use the magnifier button, then drag to move the picture. In the grid, hold the key while you drag too. Without the key, the wheel scrolls the page as usual. Click the zoom value (such as 2.0×) for the whole picture. Playback and event videos work the same way. HD shows more detail.
- **Original aspect ratio:** right-click a tile to switch between stretched to the tile and the camera's own aspect ratio.

Drag the right edge of the device list to make it wider or narrower (double-click the edge for the usual width); Playback uses the same width. Only the list scrolls: the search box and buttons stay put.

Collapse the device list with **Hide devices** for more room.

### Closing and opening the details

A camera's details sit under the picture. Press the **down arrow** in the middle of the panel's top line to close them. Only an **up arrow** stays at the foot of the page; press it to open them again. VNVR remembers your choice.

- A camera shown alone always fills the width, from the top. When there is not enough room the details are further down: scroll down, or press the up arrow at the foot of the picture.
- The grid always fills the width too. In a low window, scroll down for the remaining rows of cameras.
- With the details closed, listen, talk, snapshot and record are on the picture; point at it to see them.

### Monitoring: boxes, counts and plates

Turn on **Monitoring** in the toolbar to draw what the AI sees over the picture. It works in the grid, on every camera with AI on at once, and with one camera shown alone.

- **AI label**, bright blue: the camera is being analysed. Grey: AI is on but the camera cannot be analysed right now, for example because its signal is lost. No label: AI is off for this camera. The label shows even when **Monitoring** is off.
- **Counter** under the camera's name: ↙ is how many went in and ↗ how many went out today. Only cameras with a counting line have it.
- **Boxes** around people and vehicles have a colour for each kind. On a camera that reads plates, the plate is right under the box.

Click the word **Monitoring** beside the switch to choose what to show:

- **AI for this camera:** turns AI on or off for the camera you are watching; in the grid, for the selected one. VNVR asks before turning it off, because the camera then does not count, read plates or alert. Past results and settings are kept, and recording is not affected.
- **Plates just read:** each new plate floats up at the bottom left of the picture with the kind of vehicle, and stays for about 20 seconds. One camera alone shows up to 5 plates, the grid up to 3. Very small tiles show none.
- **People**, **Vehicles**, **Other objects**, **Counting lines and totals**, **Zones:** show or hide each kind. A greyed entry says why below it. Click **Set up** beside the reason to open the part to change for the camera you are watching: drawing a counting line or a zone, or reading plates. In the grid, click a camera first.

Boxes on many cameras at once take more processing power. You can also set up every camera on the **Monitoring** page: see [Events and AI](events-and-ai.md).

### Detections column on the right

People and vehicles that go past the cameras on screen appear at once in a column on the right, newest first. Turn on **Monitoring**, click the word **Monitoring** and choose **Detections column on the right**. The picture shrinks to make room. In the grid the column covers every camera on screen with AI on; with one camera shown alone, only that camera.

- **Search and filter:** type part of a plate, or the name of a known vehicle or person. The button beside it opens the filters: kind, violations and day. VNVR searches every stored detection of the cameras on screen.
- **In view now:** somebody or something the camera sees right now.
- **A card with a plate:** the picture of the plate and what was read. Only on cameras that read plates.
- **Close the column.** Open it again from the **Monitoring** menu.
- The icon before the name tells a person, motorbike, car, truck, bus, bicycle and violation apart.
- The column shows at most the newest 100. Choose 50, 100 or 200 at **Show at most** in the filters. Older ones can still be found by searching.
- While you point at the column or have scrolled down, the list stays still. A button says how many new ones there are; press it to go back to the top.

Click a card for the details. The ↑ and ↓ keys go to the detection above or below:

- The **plate**, its picture and how sure the reading is. Without one, VNVR says whether it was unreadable or the camera does not read plates.
- **Where and when:** camera, device, first and last seen, and the counting line crossed.
- **Add to known vehicles:** gives the vehicle a name and group. Check the plate against the picture before saving. A vehicle already on the list does not have this button.
- **Watch the recording** of that moment. The camera must have been recorded, on the recorder or on this computer.

**Whole view of the camera** is the moment the person or vehicle was seen best, with a box around it. VNVR keeps this picture only for about the latest 200 detections, until VNVR closes.

The details also name a known person, the colours worn and the rule that was broken, if any. All of this is found by the computer and may be wrong.

### Clips with AI boxes

To share or demonstrate what the AI sees, VNVR can make a second copy of a clip with the boxes, names, plates, lines and zones drawn on the picture. The plates just read float up at the bottom left, the lit **AI** sign is at the top right, and the VNVR logo with vnvr.app is at the bottom in the middle.

1. Turn on **Monitoring**, click the word **Monitoring** and choose what to show.
2. Turn on **Clips with AI boxes**. VNVR asks before turning it on.
3. Record as usual. When you stop, VNVR also makes a file ending in `-AI.mp4`, in the same folder as the clip. The message at the bottom of the window shows how far it is.

- The clip itself is unchanged, with nothing drawn on it. As evidence, use that one.
- The copy marks people and vehicles and spells out their plates. Look at it before you share it, and share it only with those who may see it.
- It works for clips recorded from live video, on cameras with AI on. If the AI saw nothing during the clip, there is no copy.
- The option is off again after you close VNVR. If it is not in the menu, this computer cannot make the copy.

### HD and SD

On a grid of several tiles VNVR opens the **sub stream (SD)** to save bandwidth; in the 1-tile layout it opens the **main stream (HD)**. When you maximize a camera from the grid the stream stays the same so the picture shows at once; pick **HD** in the Camera tab for full detail. Tiles show an HD or SD badge.

H.265 cameras play on the computer's graphics chip. If one camera's picture is not right, change how it plays under **Video decoding**, just below the HD/SD choice: see [H.265 cameras](troubleshooting.md#h265-cameras).

Tile states: **Connecting…**, **Reconnecting…** (VNVR retries on its own), **Signal lost** (the camera or channel is offline).

## Second screen

To watch on a second display, press **Second screen** in the toolbar. VNVR opens a separate window with pictures only: the grid on screen, or the camera shown alone. The button of the same name on each tile opens that camera. Drag the window to the other display and press **Full screen** (or F).

- Move the mouse to show the bar: the name of the view or camera, paging, **Back to the grid** and **Full screen**. It hides after a few seconds.
- Double-click a tile to see that camera alone, and again to go back.
- Keys: ← / → or Page Up/Page Down to page; Esc leaves full screen, then goes back to the grid.
- When you rearrange the view in the main window, the second one follows. **Auto-tour** applies too, if it was on when you opened the second window.
- There is one second window: pressing the button elsewhere changes what it shows. Closing the main window closes it too.
- It is for watching only: no sound, snapshots, clips or AI boxes. Use the main window for those.
- With both windows playing, the computer decodes more video.

## CPU, RAM and GPU in use

The foot of the left bar shows how much of the computer's **CPU**, **RAM** and **GPU** VNVR is using, a line for each with a thin bar. The longer the bar, the more: yellow from 70%, red from 90%. Press it for the parts: **App window**, **VNVR service**, **Video and AI helpers** and **Total**. CPU is the share of the whole computer; other apps are not counted.

The **GPU** line is there only on a computer with a graphics card or chip. On Windows it is the share of the busiest part of the graphics card, such as 3D or video decoding. On a Mac it is the share of the graphics chip, without AI on the Apple Neural Engine and video decoding. If GPU is not there, the computer does not report it.

### Change how it looks, or turn it off

Open **Settings › General › Appearance**, **CPU, RAM and GPU used by VNVR**, and click a look. It changes at once. The button **Change the look or turn it off** in the details opens it too.

- **Text and bars** (the default): one number a line, such as CPU 5%, RAM 0.8GB, GPU 3%, with a thin bar.
- **Text only**: the same without the bar.
- **Columns**: three upright columns, like volume meters, with a number and an icon.
- **Bars only**: three small bars without numbers, the most compact.
- **In the top bar**: one line beside the icons at the top. In a narrow window it moves to the left bar as text.
- **Off**: not shown and not measured.

Every look can be pressed for the parts, and turns yellow or red when much is in use. The choice is remembered on each computer.

## Sound and two-way talk

- **Listen:** the speaker button on a tile, or next to the tabs in the camera view. One camera is heard at a time; a speaker in the device list shows which. The button is grey when the stream has no sound: try HD, or turn audio on for the camera in the recorder.
- **Talk:** the microphone button. Click once to talk, click again to stop. A crossed-out microphone means it is off. The device needs a speaker and two-way audio; through a recorder the sound may play on the recorder itself or be refused. Talking is not available through a Hub.

## The camera view

Show one camera alone to see the tabs under it: **Camera**, **Playback**, **Events**, **AI** and **Settings**. The Camera tab has its device, channel, model, address and the stream shown. These actions are beside the tabs or in that tab:

- **Snapshot:** saves a picture of the current frame.
- **Record:** starts and stops an MP4 clip from the live picture. For a second copy with the AI boxes drawn on it, see [Clips with AI boxes](#clips-with-ai-boxes).
- **Control (PTZ):** for cameras that can move. Hold a button to move; the camera stops when you let go. The house button is preset 1; buttons 1–8 are presets. The arrow keys and + / − also move the selected camera. An Imou camera added before 0.10.0 may not show these buttons yet: press **Settings › Devices › Refresh** once.
- **Detect people and vehicles**, **Record this camera:** see [Events and AI](events-and-ai.md) and [Recording](recording.md).

Clips and pictures go to:

| | Clips | Pictures |
|---|---|---|
| Windows | `Videos\VNVR` of the installing account | the same folder |
| macOS | `~/Movies/VNVR` | `~/Pictures/VNVR` |

After saving, the message at the bottom of the window has a button that shows the file in its folder.

When this computer is a Hub, tiles watched remotely show a **Viewed remotely** badge.

## Shortcuts

The full list is also in **Help**. Shortcuts do nothing while you type in a field.

**Live wall**

| Key | Does |
|---|---|
| Alt+1 … Alt+4 | Grid of 1, 4, 9 or 16 cameras |
| 1 … 9 | Select a tile on this page |
| Enter | Show the selected camera alone, or go back to the grid |
| F | Full screen for the selected camera |
| Esc | Leave full screen, then single view, then clear the selection |
| Page Down / → | Next page |
| Page Up / ← | Previous page |

**Pan, tilt and zoom** (when the selected camera can move: the arrow keys move it instead of turning the page; hold the key, the camera stops when you let go)

| Key | Does |
|---|---|
| ↑ ↓ ← → | Pan and tilt |
| + / − | Zoom in and out |

**Mouse**

| Action | Does |
|---|---|
| Double-click a tile | Show a camera alone, or go back to the grid |
| Right-click a tile | Switch between stretched and the original aspect ratio |
| Drag from the device list | Put a camera on a tile |

Playback shortcuts are in [Playback and clips](playback.md#shortcuts).
