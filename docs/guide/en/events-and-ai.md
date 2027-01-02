# Events and AI

## Where events come from

- **From recorders and cameras:** VNVR receives the events the devices report: motion, line crossing, intrusion, video loss, tampering, and people/vehicles if the device has that smart feature. Events arrive only when the matching feature is turned on in the device.
- **From VNVR's AI on this computer:** detects **people** and **vehicles** on this computer, even for cameras without smart features.

Events are kept for 30 days.

A camera or recorder that lost its connection is on the **Lost connections** tab of the same page. See [Alerts for lost connections](lost-connections.md).

## The Events page

- Filter by **Device**, **Channel**, **Event type** and **Day** (previous / next day arrows, or pick a date).
- Each row has the picture (when there is one), time, camera, type and duration. An event still going on shows **Ongoing**.
- New events appear as they happen. Each day shows up to the latest 500 events.
- Click the picture or **Play** to open the camera in **Playback** at the time of the event.

Event types: Motion, Line crossing, Intrusion, Person, Vehicle, Video loss, Tampering, Other.

### Repeated events and pictures

When a device reports the same thing again within seconds, VNVR keeps it as **one event**. Its duration runs from the first report to the last, short pauses included.

- **Motion, tampering, other:** joined when at most 30 seconds apart. When reports never stop, a new event begins about every 10 minutes.
- **Video loss:** joined when at most 2 minutes apart, also when the recorder itself dropped off and came back.
- **Line crossing, intrusion, person and vehicle from the device:** joined only when at most 10 seconds apart, because the next one may be somebody else.

VNVR takes no picture of lost video and does not keep black pictures. Motion and other events are pictured only when an alert needs the picture. To see the moment, click **Play**.

Alerts for video loss and tampering are sent once when it begins and once when it is over, with the duration. A loss of a few seconds is a single message that already has the duration.

## Turn off the events of a device

Some recorders report motion all the time and fill the list with events and pictures. If you do not need the events of such a device, turn them off:

1. Open **Settings › Devices** and click **Turn off events** on the row of the device.
2. Read **What will change**: event recording, camera alerts, scenarios and clips that stop, or go on only for what VNVR’s AI sees.
3. Click **Turn off events** to confirm.

From then on VNVR does not receive, save, picture or report any event of the device. An alert triggered just before you turned them off may still arrive a few seconds later.

**Still works as before:** live view, continuous recording, VNVR’s AI and lost connection alerts. Events already saved stay in the list.

To use them again, click **Turn on events** in the same place. Recording, alerts and scenarios run again with the same settings.

The button is there for Hikvision and Dahua devices connected to this computer. It only changes VNVR, not the settings of the device.

## People and vehicle detection on this computer

1. On the **Live** page, select the camera.
2. In the **Details** panel, turn on **Detect people and vehicles**.
3. The first time, VNVR downloads about 75 MB of AI files (internet needed once); a progress bar shows the MB received. If the download fails, check the connection and click **Try again**.

From then on, each time a person or vehicle is seen VNVR creates an event with **a picture of that moment**. Detection runs entirely on this computer: no video is sent anywhere. (Only if you add a [question for an AI provider](ai-models.md) are pictures of that camera sent.) Event pictures are kept as they are, with nothing blurred.

Turn it on per camera, since each camera takes more processing. If this computer cannot run the AI, the Details panel says "AI detection is not available on this computer."

### Graphics card or CPU

Open **Monitor › Overview** and look at **Runs on**.

The label tells what the AI is running on:

- **DirectML**: the graphics card, on Windows.
- **CoreML**: the Mac's own chip.
- **CPU**: the computer's processor. The AI still detects, but with a lighter model and more work for the computer.

VNVR chooses by itself; there is nothing to set up. A Windows computer without a suitable graphics card uses the CPU.

If the graphics card fails while the AI is running, VNVR moves to the CPU and keeps detecting. To use the graphics card again, update its driver and restart the computer.

The **Cameras** tab shows the **fps** (frames per second) and the time per frame of each camera. If the fps drops a lot when you turn on more cameras, turn AI off where you need it least.

To detect other things, or use other models per camera and per zone, see [Choose the AI for each camera](ai-models.md).

## Plate lookup

**Monitor › Plate lookup** searches every vehicle seen by the cameras that read plates, on all recorders.

- Any part of a plate will do, such as `51F` or `123.45`. Tick **Also plates that are nearly the same** to include plates where the AI may have misread a character, such as 1 for 7 or 8 for B.
- Hours can run over midnight: choose 22:00 to 05:00 for vehicles at night.
- **Vehicle list** keeps vehicles that are or are not in the list, or those of one group. To follow vehicles that need attention, put them in a group of their own and filter by it.
- **Auto refresh** reads the first page again every 10 seconds. **Clear filters** starts over.

Vehicles are kept for 30 days. Plates are read by the computer and may be wrong: watch the video before drawing conclusions. A camera appears in the results only after you turn on plate reading in its AI settings.

## Rules: told when it matters

A rule reports when people or vehicles do one particular thing, not every time the camera sees them. A camera can have up to 16 rules.

1. Open the camera's AI settings, go to **Zones and counting lines** and draw a zone or a line.
2. Go to **Rules**, add one, and choose its type, zone, time and schedule.
3. Click **Save**. To have VNVR do something when a rule happens, use the **Behaviour** block in [Scenarios](scenarios.md).

| Rule | Reports when | Good to know |
|---|---|---|
| **Somebody lying down** | Somebody lies in the zone longer than the time set | Draw the zone on the floor, without beds and sofas. It may miss somebody who lies towards the camera. |
| **Using a phone, standing or sitting still** | Somebody stands or sits still with a phone on them, longer than the time set | The camera also needs a model that finds phones. Walking past with one does not count. |
| **Vehicle leaves its zone** | A parked vehicle is taken out of the zone | It cannot tell the owner from a stranger. The sample **Watch over a parked motorbike** adds a face check. |
| **Somebody beside a parked vehicle** | Somebody stays beside a parked vehicle longer than the time set | Whoever parked it is left alone. |

Rules run on this computer and can be wrong or miss cases. Try them on your camera before you rely on them. If the phone rule misses too much, lower the time to 5 to 10 seconds.

AI events work everywhere else too: the Events page, [event recording](recording.md) and [alerts in Telegram or Zalo](telegram.md).
