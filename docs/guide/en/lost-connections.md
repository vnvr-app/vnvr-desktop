# Alerts for lost connections

VNVR watches your recorders, cameras and the recording on this computer. When something is lost, it tells you under the bell and can send a Telegram or Zalo message. When it is back, you get one more message saying how long it was away.

Watching is on from the start. **Messages are not**: turn them on with the steps below.

You are told when:

- a whole recorder or camera does not answer;
- a camera on a recorder has no picture;
- this computer cannot record a camera, its disk is full, or the recording folder is disconnected.

## Turn on messages

1. Add a Telegram or Zalo account if you have none. See [Accounts for notifications](telegram.md).
2. Open **Events**, choose the **Lost connections** tab and click **Set up alerts**.
3. Turn on **Send a message**. **Send to** appears below it.
4. Under **Send to**, tick each person or group that gets the messages. Nobody is ticked at first, and you need at least one to save.
5. Click **Save**.

## Device status

Open **Events › Lost connections**. **Now** shows how each device is doing. **History** keeps what was lost in the past year.

| State | Meaning |
|---|---|
| **Connected** | The device answers |
| **Not answering** | Just lost; the wait is not over, so nothing is told yet |
| **Lost** | Away for longer than the wait |
| **Cameras lost** | The recorder works, but a camera has no picture |
| **Keeps dropping** | Lost and back several times within an hour |
| **Not watched** | You cleared this device |
| **Cannot be watched** | Webcams and phones used as cameras |

## Settings

- **Wait before alerting**: a shorter loss is not told and not kept. A recorder that restarts needs about two minutes; on an unsteady network, choose 5 or 10 minutes.
- **Send a message**: when something is lost and when it is back. What is lost together comes in one message.
- **Send to**: the people and groups that get the messages, listed by the account that sends. It shows only while **Send a message** is on.
- **Quiet hours**: nothing is sent in this time. One message at the end sums it up. The quiet hours of each account do not apply here.
- **What is watched**: clear the devices you switch off yourself. Click the number of cameras to clear single cameras.

When a change means you would be told less, VNVR says exactly what you would miss before it saves. Click **Save anyway** if that is what you want.

## When a connection keeps dropping

After three losses within an hour VNVR sends one **Connection keeps dropping** message. It then sends nothing more about it until the connection has been steady for 30 minutes, or gone for 30 minutes. Check the cable, the power and the switch.

## What VNVR cannot see

- **This computer itself loses power or its network**: nothing can send a message. If VNVR was cut off for three minutes or more, you are told once it runs again.
- **Single cameras, ONVIF and RTSP devices**: VNVR only checks that the device answers on the network. A camera that answers but has a broken picture is not reported.
- **A camera that never had a picture** since VNVR began watching, such as an empty channel of a recorder: not reported.
- **Webcams and phones used as cameras**: not watched.

## No message?

1. Open **Set up alerts** and check that **Send a message** is on, with the right people or groups.
2. Check that it is not within **Quiet hours**.
3. Check that the device is not **Not watched**.
4. Open **Settings › Notifications** and send a test from that account.

To try it for real, unplug the network cable of one camera, wait about two minutes longer than the wait you set, then plug it back in.

## Privacy

The watching happens on this computer. A message has the names of the device, the camera and the computer, and the time, but no picture. It goes straight from this computer to Telegram or Zalo, not through a VNVR server.
