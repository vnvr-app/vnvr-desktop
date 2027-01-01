# Scenarios: the camera sees, VNVR acts

A scenario joins what a camera sees to what should be done. For example: a stranger at night, take a picture, ask an AI whether they are climbing the gate, and if so speak through the speaker and send a Zalo message.

The computer running VNVR must be on for scenarios to run.

## Start from a sample

Open **Scenarios** in the left column.

1. **Your scenarios.** The switch on a card turns the whole scenario on or off. The number on **Scenarios** in the left column says how many are on.
2. **Samples**: stranger at night, classroom, phone during working hours, unknown vehicle at the gate, smoke or fire, dog on the sofa, somebody has fallen, watch over a parked motorbike, nobody at the post. **Blank scenario** has only the Start block.
3. **New scenario** also opens an empty drawing.

A sample needs three more things from you:

1. Click the **Start** block and choose the cameras.
2. Click each block with a warning sign and fill in what is missing, such as the AI provider.
3. Click **Try it**, then **Save** and turn the scenario on.

## The drawing

1. **Blocks.** Drag a block onto a wire or the ground, or click it to add it at the end.
2. **Wires.** Point at one to see two buttons: **+** puts a block in between, the bin removes the wire.
3. **The settings of the block** you selected. **Use this block**, or the power button on the block itself, turns off one block without removing it: the run passes over it and goes on. If you turn off an event block right after Start, that event no longer starts the scenario. The button at the top right of the chosen block removes it.
4. **The switch of the whole scenario.**

To join two blocks, drag from the dot under one to the other. A dot can have several wires, and those ways all run. **Tidy up** arranges the drawing again.

### Blocks that start a scenario

The block right after **Start** is the event that starts a run. You can put several there; the one that happens starts its own way.

| Block | Runs when |
|---|---|
| **Detect** (Person, Vehicle, Dog...) | The camera sees it. The list comes from the models on this computer, so [adding a model](ai-models.md) adds blocks. |
| **Behaviour** | An [AI rule](events-and-ai.md) of the camera happens, such as loitering, somebody lying down or a vehicle leaving its zone. |
| **Licence plate read** | The camera has read the plate of a vehicle. |
| **Camera reports** | No picture, camera covered or motion, as told by the camera or recorder. |
| **On a timer** | Again and again, or at a set time on the days you choose. Good for questions to an AI, such as "is there smoke?". |
| **Receive a webhook** | Another system calls VNVR. See [Receive a webhook](#receive-a-webhook). |

### Blocks that check and branch

Each result goes its own way.

| Block | Ways |
|---|---|
| **Recognise a person** | Known, Stranger, Face not clear. Faces are compared on this computer only. |
| **Ask AI** | Yes, No, Not sure. The picture is sent to the AI provider you choose. |
| **Plate on the list** | Yes, No. The vehicles are in **Monitor › Vehicle management**. |
| **Between hours** | Yes, No. |
| **Compare a value** | Yes, No. Compares the AI's answer, the response of an API, webhook data, a plate or a name with what you type. |
| **Do not repeat** | Yes, No. Each camera goes the Yes way only once in the time you set. |
| **Detect** further down | Yes, No: does the camera see it right now? |

### Blocks that do something

- **Take a picture**: the whole picture or a close up, from the camera that saw it or another one.
- **Send to Telegram**, **Send with Zalo Bot**, **Send with Zalo Chat**: choose the account, then tick each person or group that gets the message. Nobody is ticked at first, and you need at least one to turn the scenario on. You can add an account right in the block. See [Accounts for notifications](telegram.md).
- **Notify in the app**: shows a notice, with a sound if you like.
- **Play on a speaker**: reads your words aloud on **This computer**, or sends them to a speaker elsewhere through an **API or webhook**. Click **Play it now** to hear it first.
- **Call an API**: sends a request to another system and uses the response in later blocks.
- **Send to a webhook**: sends the words and the picture to n8n, Home Assistant or your own software, in VNVR's own format.
- **Run Python**: runs your code in a sandbox. macOS only.
- **Save to Events**: shown on the Events page with the picture.
- **Wait**: stops for a while, then runs the next block.

Blocks that send or call out also have **Wait at most** and **Tries again when it fails**.

### Fill in details

Below the message are buttons for the camera, the time, the person's name, the plate and the AI's answer. Click one to insert it; VNVR puts in the real details when it runs.

A camera needs a moment to read a plate. A message with the plate in it waits up to 15 seconds when a vehicle comes into view, or 5 seconds for other events. If no plate is read, the message says so. Plate reading must be on for the camera.

## Hours and rest

Click the **Start** block to set:

- **When**: all day, or between hours. Hours past midnight work too, such as 22:00 to 06:00.
- **Rest between two runs**: counted for each camera, so that somebody standing there does not cause message after message.
- **Something new while it runs**: ignore it, wait and then run, or run side by side.

## Try it

1. **Run for real** does everything once: the speaker plays, messages are sent. It works while the scenario is off. If something leaves the computer, VNVR asks first. **Simulate** only shows the way; nothing is sent or played.
2. When simulating, you choose the result of each check.
3. The way it took is green. A finished block has a tick, a failed one a red mark.
4. The result. While it runs, there is a **Stop** button here.

The **Try it** button in the bar at the top uses the choice made here. At first that is **Run for real**.

The **Past runs** tab keeps the latest runs. Click one to see the way it took, then click a block to see what it **Took in** and **Passed on**, its picture and its error.

## Turn it on

1. What VNVR will do by itself, without asking again.
2. What leaves the computer, and where it goes.
3. What is switched on in the cameras' AI because the scenario needs it. Turning the scenario off does not undo it.

**You still have to do this** appears when something is missing, such as a linked Zalo chat. Until then that block does nothing.

### When a step fails

VNVR tells you under the bell. Click the notice to open the very run that failed. In the **Start** block, under **When a step fails**, you can choose to be told in Telegram or Zalo too, and who gets that message. A failure that goes on is told at most once an hour, and again when it works.

## Call an API and receive a webhook

### Call an API

1. Add **Call an API**, choose the method and type the URL. Add parameters, headers, authentication and a body if needed.
2. Click a field, then choose what to insert, such as `{camera}` or `{plate}`. In JSON, put text between double quotes.
3. Click **Send once to see the answer**. The request is really sent, so VNVR asks first.
4. In a later block, click the field of the response you need, or type `{reply.name.of.field}`.

A 2xx status goes the **Succeeded** way, anything else **Failed**. The Failed way can still read the response, such as `{reply.error.message}`. When a system reports an error with status 200, check the field with **Compare a value**.

**Accept a self-signed certificate** works only for addresses of your own network.

### Receive a webhook

1. Put **Receive a webhook** right after **Start** and copy its address. It holds a secret key: whoever has the address can start the scenario.
2. Save the scenario and turn it on. The port is open only while such a scenario is on.
3. Run the command shown in the block to try it. Click **Get the last call** to choose fields from real data.

VNVR answers only this computer and your own network, over HTTP or HTTPS. HTTPS uses a self-signed certificate, which the caller has to accept. To call from the internet, use a tunnel or a VPN. Do not open the port on your router.

## Run Python

**Run Python** works on macOS only. The code runs in a sandbox: it cannot read other files, passwords or VNVR's data, nor reach your own network.

1. Write a function `run(data)`. What it returns can be used in later blocks. Or click **Bring in a project from GitHub** and paste the address of a public project.
2. Add the values the code needs, and packages from pypi.org if any.
3. If it needs the internet, choose **Only these sites** and name them. **Any site** is less safe.
4. Click **Read and confirm**. Read all of the code and the suspicious signs VNVR points out before you allow it. After a change of the code, packages, sites or the use of the picture, you confirm again.
5. Click **Install**. The first time, VNVR downloads Python, about 23 MB.

A project from GitHub is held at one commit. **Look for a new version** shows every changed line before you use it.

Code without suspicious signs can still be harmful. What you give it can be sent to the sites you allow, and files it writes are not encrypted. You are responsible for the code you allow.

## Detect falls

There are two samples. Both send pictures to the AI provider you choose.

| Sample | When it asks the AI | Pictures a day, one camera |
|---|---|---|
| **Somebody has fallen** | Every minute | About 1,440 |
| **Somebody has fallen, filtered here** | When this computer sees somebody lying down, and every 10 minutes | From about 144, may miss more |

For the filtered one, draw a zone on the floor, leaving out beds and sofas, and add the rule **Somebody lying down** to the camera.

Do not rely on this alone to look after somebody who may fall: the AI and the rule both miss cases.

## Share a scenario

- **Share** on a card or in the drawing saves the scenario as a JSON file, or copies it as text. Cameras, people, chats, addresses and keys are not in it. Read what you wrote before you send it.
- **Import** opens somebody else's file. An imported scenario is always off. Choose the cameras, accounts and addresses again, and look at each block before you turn it on.

## Voices

VNVR uses the computer's own voice at first. For a more natural one, open **Voices** in the **Play on a speaker** block and enter your own Azure Speech or Google Cloud key. The words are then sent to that service. Each block can have its own voice, speed and volume. When the service fails, the computer's voice reads instead.

## Scenarios and monitoring

[The AI of a camera](events-and-ai.md) decides **what is seen**. A scenario decides **what happens next**.

- If the AI of a camera is off, its detection blocks do not run. While monitoring is paused, no scenario starts by itself.
- Alerts you set on a camera are sent separately. If an alert and a scenario both send to the same chat, you get two messages.

## Use it fairly

- An AI can be wrong. Do not let a scenario judge a person: send the picture to someone who can look. Words on a speaker should remind everybody, not name one person.
- Tell the people who may be recorded, above all in classrooms and at work, and follow the rules where you live.
- The smoke or fire scenario does not replace a fire alarm.
- Scenarios and AI settings are encrypted on this computer. A [VNVR backup](backup.md) includes them.

A computer can have 50 scenarios of up to 60 blocks each. VNVR cannot yet play through a camera's own speaker or play sound files.

## When something goes wrong

| You see | What to do |
|---|---|
| A scenario is on but does not run | See whether the Start block says AI is off, whether monitoring is paused, and whether the hours are right. |
| **A camera is not set up for it** | Click that line to switch on what the camera lacks. |
| The plate is always missing | Turn on plate reading for the camera. It must see plates clearly and stand close to where vehicles pass. |
| The speaker is silent | Click **Play it now** in the block. Check the volume of the computer running VNVR, not the one you are viewing from. |
| No Zalo or Telegram message | Open the account in **Settings › Notifications**, click **Save and send a test**, then look at the error in **Past runs**. |
| Too many messages | Raise **Rest between two runs** or **How long in view**, or add a **Do not repeat** block. |
| `curl` to the webhook answers `"started": 0` | The scenario is outside its hours or resting. |
