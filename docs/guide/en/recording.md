# Recording on this computer

Your recorders keep recording as before. Recording on this computer is a **second copy** of the cameras you choose: useful to keep a copy somewhere else, or for cameras without a recorder.

## The master switch (off by default)

Nothing is recorded on this computer until you turn on **Settings › Recording settings › Record on this computer**. VNVR then asks again and spells out that, while recording:

- The VNVR service keeps running after you close the app.
- This computer **does not go to sleep on its own**. The screen can still turn off; a laptop still sleeps when its lid is closed.
- Recordings use disk space; the oldest are deleted when space runs low.

What happens when the app is closed depends on the OS: on Windows the VNVR service always runs in the background and keeps recording. On macOS VNVR keeps recording after you close the app and, depending on how it was installed, starts again when you sign in; the Settings page says which applies to your computer.

While recording, the top bar shows a red **Recording now** badge; click it to open the recording settings. It turns into an amber **Recording paused** when the disk is almost full.

## Choosing cameras to record

With the master switch on, select a camera on the **Live** page, then in the **Details** panel under **Record on this computer**:

- **Record this camera**: on or off for that camera.
- **Quality**: **HD** keeps full detail; **SD** takes about a fifth of the space.
- **When**:
  - **Always**: records all the time.
  - **Schedule**: click **Edit schedule**, choose **Continuous**, **Events only** or **Off** and paint over the hours of the week (with **Working hours** and **Nights and weekends** to start from). Times follow this computer's clock.
  - **Events**: records only around events, all week.

**Event settings** (for "events only" hours): the event types that start recording (including people and vehicles from [VNVR's AI](events-and-ai.md)), seconds **before the event** (up to 30) and **after the event ends** (up to 120). Events close together go into one file. To keep the seconds before an event, VNVR keeps the camera stream open and remembers the last few seconds. With no event type chosen, nothing is recorded in "events only" hours.

## Disk and folder

In **Settings › Recording settings**:

- The disk bar shows how much VNVR's recordings use, the free space, and how many cameras are recording.
- **Folder**: where recordings go. A separate disk is best; network drives are not recommended. Type the path, then **Use this folder**.
- **Keep recordings**: 7, 14, 30, 60 or 90 days, or **Until space runs low**. When space runs low, the oldest go first anyway.
- **Keep free space**: 10, 15, 20 or 30%. Below this, the oldest recordings are deleted.
- With under 10% or 10 GB free on the disk, recording **pauses** and the settings page says so: free some space or choose a folder on another disk.

## Playing back recordings from this computer

On the **Playback** page, choose **This computer** as the source (see [Playback](playback.md)).
