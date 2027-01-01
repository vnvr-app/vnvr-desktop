# Accounts for notifications: Telegram, Zalo Bot, Zalo Chat

VNVR sends messages, with a picture when there is one, to the chats you choose. The computer running VNVR must stay on and online.

Open **Settings › Notifications**. Add as many accounts as you need. Bots you linked in an older version are kept.

| Channel | Sends as | Good to know |
|---|---|---|
| **Telegram** | A bot you create in Telegram | |
| **Zalo Bot** | A bot you create in Zalo | A free bot can send about 3,000 messages a month |
| **Zalo Chat** | A personal Zalo account | Not official, the account may be locked |

## Add a Telegram bot

1. In Telegram, open **@BotFather**, send `/newbot` and follow the steps. It replies with the **bot token**.
2. In VNVR, click **Add a bot** under Telegram, paste the token and click **Check and add**.
3. Connect a chat as shown on the screen. A bot cannot write first, so open it and press **Start**, or add it to a group.
4. Click **Save and send a test**.

You can also type a chat id. Group ids start with `-100`. For a public channel, make the bot an administrator and use `@channelname`.

## Add a Zalo bot

1. In the Zalo app, search for **Zalo Bot Manager**, open it and choose **Create bot**. The name must start with "Bot". Zalo sends you the token in a message.
2. In VNVR, click **Add a bot** under Zalo Bot, paste the token and connect a chat.

## Zalo Chat: a personal Zalo account

**Zalo may lock or ban this account.** This is not an official Zalo connection. VNVR signs in like Zalo Web through [zca-js](https://github.com/RFS-ADRENO/zca-js), an open source library that Zalo neither makes nor supports. You use it at your own risk. Use a spare account, and choose Zalo Bot when a bot is enough.

1. Click **Sign in** under Zalo Chat, read the warning and confirm it.
2. Open Zalo on your phone, scan the QR code and confirm the sign-in.
3. Choose the friends or groups to send to, then click **Save and send a test**.

Zalo may sign the account out at any time, for example when you open Zalo Web elsewhere. VNVR then tells you under the bell to sign in again.

## Alerts and scenarios

- **Send alerts here**: every camera and AI alert goes through all accounts with this on. Which events alert is chosen on each camera.
- **Quiet hours**: no alerts between the times you set, by this computer's clock.
- **Scenarios** send from the account you choose in the block, also when its alerts are off. See [Scenarios](scenarios.md).
- **Lost connections** have their own settings, quiet hours included. See [Alerts for lost connections](lost-connections.md).
- When you remove an account in use, VNVR names the scenarios that will no longer send.

## Notifications in VNVR

A new notification shows at the bottom right of every page, with a soft sound. Click it to open the exact place. The full list is under the bell; the speaker button there turns the sound off. Urgent ones still sound.

## Privacy

Tokens and sign-ins are encrypted on this computer. Messages and pictures go from this computer straight to Telegram or Zalo, not through a VNVR server. Pictures are the originals, not blurred; send them only to people you trust.
