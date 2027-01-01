# Recording on this computer

Your recorders keep recording as before. Recording on this computer is a **second copy** of the cameras you choose: useful to keep a copy somewhere else, or for cameras without a recorder.

To keep another copy elsewhere, in case the computer breaks or is stolen, see [Back up recordings to your own storage](recording-backup.md).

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
- **Folder**: where recordings go. A separate disk in the computer is best. To change it, see [below](#another-folder-a-nas-or-a-network-drive).
- **Keep recordings**: 7, 14, 30, 60 or 90 days, or **Until space runs low**. When space runs low, the oldest go first anyway.
- **Keep free space**: 10, 15, 20 or 30%. Below this, the oldest recordings are deleted.
- With under 10% or 10 GB free on the disk, recording **pauses** and the settings page says so: free some space or choose a folder on another disk.

## Another folder, a NAS or a network drive

By default recordings are kept on this computer's disk. You can choose another disk, a NAS or a network drive. **A separate disk in the computer is still the safest**; a network folder works, with risks.

1. In **Settings › Recording settings**, click **Choose folder** or type a path, for example `/Volumes/NAS/VNVR` on macOS or `\\NAS\VNVR` on Windows.
2. For a `\\computer\folder` address on Windows, enter the **User name on the NAS** and the **Password** if the NAS needs them.
3. Click **Use this folder**. VNVR writes a test file, then shows a dialog; nothing has changed yet:

4. Click **Accept the risks and use it**.

Earlier recordings stay in the old folder and still play; new ones go to the new folder. To go back, click **Back to the default folder**.

### When the NAS is not connected

VNVR **records to the default folder** on this computer by itself, and tells you at the notification bell and in **Settings › Recording settings**. When the NAS is back, VNVR returns to it by itself and tells you again.

- Around a minute of video can be lost at the switch.
- This computer's disk fills up. When space runs low, the oldest recordings in the default folder are deleted.
- What was recorded meanwhile is not moved to the NAS, but still plays in VNVR.
- Recordings on the NAS cannot be watched until it is back.

### For steady recording to a NAS

- Connect the computer and the NAS by cable, not Wi-Fi. Each HD camera writes about 2 to 8 Mb/s all the time.
- Turn off the NAS's sleep mode.
- Recordings are not encrypted: let only people you trust open that folder.

## See and free disk space

Open **Settings › Disk space** to see how much room pictures and video take on this computer, and to delete pictures when you need to.

- **The disk bar**: pictures, recordings, saved clips and pictures, other files and free space. When recordings are on another disk, that disk gets its own bar.
- **Measure again**: updates the numbers.
- **See pictures**: opens the page with that kind of picture.
- **Clean up** on a row deletes pictures of that kind only; **Clean up pictures** deletes several kinds at once.

For **People and vehicles going past**, **Licence plates and their vehicles** and **Found by searching recordings**, **See pictures** opens **Search with AI** on the Playback page; choose what to look for and search to see them.

Pictures older than 30 days are deleted automatically, except those of confirmed violations. Clean up by hand only when you want the room sooner.

### Where pictures go

Pictures of events, people, vehicles, plates and violations have a folder of their own, apart from the recordings. By default it is inside VNVR's data. To use another disk or a NAS, open **Settings › Disk space › Where pictures go**:

1. Type the **Folder**, or click **Choose folder**.
2. Click **Use this folder**. VNVR writes a test file, then asks again; nothing has changed yet.

Remember:

- Pictures taken so far stay in the old folder and are still shown. **Do not delete the old folder.**
- Pictures are not encrypted: anyone who can open the folder can see faces and plates.
- While the NAS is not connected, new pictures go to the default folder. VNVR uses the NAS again by itself when it is back, but does not move the pictures kept meanwhile.
- The folder of video recordings is set separately, see [Another folder, a NAS](#another-folder-a-nas-or-a-network-drive).

### Clean up pictures

1. Choose **All pictures**, or only those older than 1, 3, 7 or 14 days.
2. Tick the **kinds** to delete.
3. Check **how many pictures and how much space** will go. This cannot be undone.
4. Read **what stays**, then press the **Delete** button.

VNVR deletes in the background; you can go on using the other pages. These always stay:

- Events, plates read, counts, visits and violations stay in the lists, without a picture.
- Recordings, the clips and pictures you saved, settings, and the pictures you added to recognise people.
- Pictures of confirmed violations, and faces that wait for your answer.
- Backups made earlier keep their event pictures, if they include pictures.

Pictures of **Recognised people** are inside VNVR's database: the room they leave is used again for new data, so the disk does not show more free space right away.

On the web interface of VNVR Server, cleaning up asks for the administrator password again. Paired phones and computers cannot do it. Every clean-up is written in the **Audit log**.

To use less space for **recordings**, change **Keep recordings** or **Keep free space** above. VNVR never deletes the clips and pictures you saved.

## Playing back recordings from this computer

From a phone or another computer, these recordings play through the Hub. On the **Playback** page, choose **This computer** as the source (see [Playback](playback.md)).
