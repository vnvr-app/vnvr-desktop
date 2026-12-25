# Telegram alerts

VNVR sends a message, with the event picture when there is one, to your Telegram chats when a camera has an event. The computer running VNVR must stay on and online.

The settings are in **Settings › Notifications › Telegram alerts**.

## Creating a bot and getting a chat id

1. In Telegram, open **@BotFather**, send `/newbot` and follow the steps. It replies with the **bot token**.
2. Open your new bot and press **Start** (or add it to a group). A bot cannot write to you first.
3. Get the chat id: after sending the bot a message, open `https://api.telegram.org/bot<token>/getUpdates` in a browser, with your token in place of `<token>`, and copy the `id` of the chat. Group ids start with `-100`. For a public channel, add the bot as an admin and use `@channelname`.

## Settings

- **Bot token**: kept encrypted on this computer and never shown again. Once saved, type a new token only to replace it; **Remove token** to drop it.
- **Chat ids**: one per line, up to 10.
- **Events**: the event types to report (by default: person, vehicle, line crossing, intrusion, tampering).
- **Cameras**: **All cameras** or **Chosen cameras**.
- **Wait between alerts**: after an alert, the same camera stays quiet this long (30 seconds to 30 minutes, 1 minute by default), so a long event does not flood the chat.
- **Quiet hours**: no alerts between **From** and **To** (this computer's clock).

Click **Save**, then **Send test** to check: VNVR says how many chats the test message reached.

Turn on **Send Telegram alerts** to start receiving alerts.

## Privacy

Messages and event pictures go from this computer straight to Telegram, not through VNVR's servers. Event pictures are the original pictures, with nothing blurred; send them only to chats you trust.
