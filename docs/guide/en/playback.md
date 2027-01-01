# Playback and clips

The **Playback** page plays recordings day by day, on a 24-hour timeline.

## Picking a camera and a day

- On the left, cameras are listed by device. Click a camera to play it back.
- **All** next to a recorder's name: plays every online camera of that recorder together, in a grid. Click a tile to select it (the timeline and controls act on it), double-click to show it alone; **Back to the group** returns to the grid.
- Pick the day at the top right: previous / next day arrows, or click the date to pick it from a calendar.

Playback of the recorder's recordings works with Hikvision and Dahua devices. Other devices show "This device cannot play recordings yet."

## Recordings from

If this computer records too (see [Recording](recording.md)), the toolbar has a **Recordings from** choice: **Recorder** (kept by the recorder) or **This computer** (kept on this computer). From the recorder, pick **HD** (main stream) or **SD** (sub stream, lighter).

### Recordings of another computer, through its Hub

When this computer watches cameras through a [Hub](hub.md), the **Recorder / This computer** switch is there too. Here **This computer** means the one that runs the Hub: its recordings are read from its own disk or NAS.

- No server to set up, no port to open and no tunnel: recordings travel over the Hub's own connection.
- When you switch, the video stays at the moment you were watching, if the other source has a recording of it.
- When a recording ends, VNVR goes on with the next one of the day.
- A camera that is offline can still be played back from the computer.

The switch appears only when the computer that runs the Hub has a VNVR version with this feature, and your access includes **playback**. On the phone it is called **Recorder / Computer**; update the phone app too.

## The timeline

- Coloured spans are the times with recordings; event recordings and event markers are shown differently.
- **Click** the timeline to play from that moment.
- **Hold Ctrl (⌘ on a Mac) and scroll** to zoom, **drag** to move when zoomed in; **Whole day** shows all 24 hours again.
- Back / forward 30 seconds, play / pause.
- **Speed** 1×, 2×, 4×, 8×. Some recorders cannot play faster yet; then the speed buttons are off, with the reason.

### Shortcuts

Click the timeline first, then:

| Key | Does |
|---|---|
| Space | Pause or play |
| ← / → | Back or forward 1 minute |
| Shift+← / Shift+→ | Back or forward 1 hour |
| + / − | Zoom the timeline in and out |

## Saving clips and pictures

- **Record from here** (the red round button): starts saving an MP4 clip from what is playing; click again to stop. Not needed with **This computer** as the source, since that is already recorded here.
- **Save picture**: saves the frame being played.

Clips and pictures go to the same folders as clips from live view (see [Live view](live-view.md)). H.265 clips are labelled so that the macOS player (QuickTime) opens them too; the video itself is not re-encoded.

## From the Events page

Click **Play** on an event on the **Events** page: Playback opens on that camera at the time of the event.
