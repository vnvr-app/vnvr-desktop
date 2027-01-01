**English** · [Tiếng Việt](scenarios.vi.md)

# Scenarios

A scenario is a drawing: Start, one event, then checks that branch and actions. Source: `core/internal/flows` (engine), `core/internal/app/flows.go` (cameras, storage, RPC), `ui/src/lib/flows` and `ui/src/components/flows` (editor).

## How it works

```
camera ── vnvr-ai ── ai.Manager ──┬─ FlowAppear   something came into view, a better picture, gone
                                  ├─ FlowTracks   plates read while the vehicle is in view
                                  ├─ flowPlate    the final plate
                                  └─ flowFace     known person, stranger
camera / recorder events ─────────── flowEvent
Engine.Tick ──────────────────────── hold time, clock
                                         │
                                    flows.Engine: match the event blocks, rest, hours, busy
                                         │
                                    a run: block by block, branches at the same time
                                         │
                                    flows.Deps (core/internal/app/flows.go): pictures, AI providers, chats, speaker, webhook, events
```

- **The engine knows no camera, network or database.** Everything outside goes through `flows.Deps`, so the tests run with a fake one and a fake clock.
- **Core and editor each know the blocks.** `blocks` in `flow.go` and `SHAPES` in `graph.ts` list the outputs of every block and must agree. The core has the last word: it checks every scenario again when it is saved and turned on.
- **Two switches.** The camera's AI switch decides what is seen at all: off, the camera is not analysed and its own questions to AI providers wait. The scenario's switch decides what is done about it. Turning a scenario on offers to switch on what its cameras lack (`needs`); turning it off leaves that on.
- **A test run is a real run.** `flows.run` uses the same code as an event, with a picture taken now. Only `flows.try` does nothing.

| Where | What |
|---|---|
| `core/internal/flows/flow.go` | Format, limits, `Normalize`, `Problems` |
| `core/internal/flows/engine.go` | Events, runs, waiting for faces and plates, progress |
| `core/internal/speech` | Reading aloud on each operating system |
| `core/internal/pybox` | The sandbox, Python and packages of `python` blocks |
| `core/internal/app/flows.go` | Storage, RPC, `Deps`, `needs` and `sends`, history |
| `ui/src/lib/flows/graph.ts` | Drawing: joining, inserting, tidying, the same checks for the editor |
| `ui/src/lib/flows/blocks.ts` | Names, icons and one-line descriptions of the blocks |
| `ui/src/lib/flows/flows.svelte.ts` | Editor state, undo, saving, following a run |
| `ui/src/lib/flows/templates.ts` | Ready-made scenarios |
| `ui/src/lib/flows/share.ts` | Scenarios as files to pass on |
| `ui/src/components/flows/` | Page, canvas, palette, settings of a block |
| `ui/src/core/mock/flows.ts` | The mock core (`pnpm dev:mock`) |

## Adding a block

1. `flow.go`: the type, its entry in `blocks`, its fields in `Cfg`, and their limits in `Normalize` and `Problems`.
2. `engine.go`: what it does, in the runner. Anything outside the engine is a new method of `Deps`, done in `app/flows.go`.
3. If it sends something off the computer, add it to `flowSends`, so turning on asks first. If the camera must have something on, add it to `flowNeeds`.
4. `types.ts`, then `SHAPES`, `blocks.ts`, the form in `FlowBlockForm.svelte`, `FIELDS` in `share.ts`, and the mock.
5. Tests in `flows_test.go` and `flows.spec.ts`, the table below, and `ui/locales/vi.json`.

## Format

`Flow {id, name (≤ 60), icon?, on, nodes: [{id, type, x, y, cfg}], edges: [{id, from, port, to}], updated}`. At most 50 scenarios, 60 blocks and 120 wires each, texts ≤ 1000. Exactly one `start`, no loops. An output may have several wires: they all run.

| `type` | `cfg` | Outputs | What it does |
|---|---|---|---|
| `start` | `cams` (≤ 64), `rest` s, `busy: skip\|queue\|both`, `from`, `to`, `alarm: tele\|zalo\|zchat`, `identity?` | out | The one beginning. `rest` counts per camera; no hours is all day. `alarm`: see Running |
| `see` | `class`, `zone?`, `hold` s | yes, no | Right after Start: the event (only `yes`). Further on: is it in view now? |
| `behave` | `rule`, `zone?` | yes | Event: an AI rule of the camera: `loiter`, `line_cross`, `crowd`, `parked`, `left_zone`, `near_vehicle`, `lying`, `using_phone`. `zone` is the area or line of the rule |
| `plate` |  | yes | Event: a plate was read |
| `device` | `kind: loss\|tamper\|motion` | yes | Event from the camera or recorder |
| `clock` | `every` s, or `at` "HH:MM" and `days?` (0 is Sunday; none: every day) | yes | Event: time has passed, or it is that time. A time slept through is not made up for |
| `call` | `key` (24–64 of `A-Za-z0-9_-`), `pick?` | yes | Event: another system called this computer; see Being called |
| `face` | `people?`, `wait` s | known, stranger, unsure | Compared on this computer; `unsure` when no clear face came in time |
| `ask` | `service`, `question`, `fail` | yes, no, unsure | Sends the picture to an AI provider; `fail` is the output taken on an error or at the daily limit |
| `list` | `group?` | yes, no | Is the plate in the vehicle list? |
| `hours` | `from`, `to` | yes, no | Local time, may pass midnight |
| `snap` | `cam?`, `object` | out | Takes the picture later blocks use |
| `zalo`, `tele`, `zchat` | `identity` (the account that sends), `chats` (at least one; empty: nobody gets it and the scenario cannot be turned on), `text`, `picture` | out | Message. See Accounts |
| `notice` | `text`, `loud` | out | In the app |
| `hook` | `url`, `text?`, `picture` | out | `vnvr.scenario` webhook |
| `http` | `method`, `url`, `query?`, `headers?`, `auth?: bearer\|basic` with `user`, `secret`, `body?: json\|text` (`raw`) or `form\|multi` (`fields`), `picture?`, `pick?`, `selfSigned?` | yes, no | A request of the user's own making; see Calling an API |
| `python` | `code`, `key`, `fields?`, `picture?`, `internet?` with `hosts` (`*`: any), `packages?`, `repo?` | yes, no | The user's own code in a sandbox; see Running Python |
| `cond` | `left: data\|answer\|reply\|status\|person\|plate\|camera`, `op: is\|not\|has\|hasnot\|more\|less\|empty\|filled`, `value`, `pick?` (which value of `reply` or `data`) | yes, no | Compares what is known so far. Letter case does not count; `more` and `less` need numbers |
| `mark` | `label` | out | Stores an `other` event with the picture; it never starts a scenario |
| `speak` | `where: computer\|remote`, `url`, `text`, `volume` %, `voice?`, `rate?` (50–200 %) | out | This computer's speakers, read by the voice chosen (see Voices), or a `vnvr.scenario` webhook with `speak: true` |
| `once` | `gap` s | yes, no | `yes` once in `gap` on each camera, else `no`. Counted in memory: a restart begins anew. A run by hand always goes on as `yes` and is not counted |
| `wait` | `secs` | out | The run stands still, then goes on |
| `end` |  |  | Ends the branch; optional |

Blocks that call something outside (`ask`, `snap`, `zalo`, `tele`, `zchat`, `hook`, `http`, `python`, `speak` with `remote`) also take `limit`, the seconds one try may last (0: as long as the service allows), and `retry`, further tries after a failure (3 s apart).

Numbers are the user's choice: the core refuses only what is not a sensible number (below 0, a time of 0 where there must be one, over 366 days or 1000 tries), volume above 100 % and speed outside 50–200 %. A message whose answer came too late may be sent twice.

Texts may hold `{camera}`, `{time}`, `{person}`, `{plate}`, `{answer}`, `{reply}` and `{status}` (of the last `http` or `python` block before; `python` has no status), `{data}` (what the caller of a `call` block sent). `{reply.data.0.name}` and `{data.door}` are one value inside the whole JSON, whatever `pick` says; empty when it is not there.

When the run did not begin with a `plate` event, `list` and a text with `{plate}` wait for the camera to read a plate: up to 15 s after a vehicle came into view, 5 s after anything else (not after `clock`). The plate of a vehicle parked there before is not taken for one that came. `needs` then includes `plates`. A plate or person nobody knows is written as “plate not read” or “somebody not recognised”. `speak` reads a plate sign by sign.

A node may have `off: true` (not Start and End). An event block then starts nothing. Any other block is passed over: the run goes on along its first output (`face`: `stranger`, `list`: `no`), and the step has `skip: true`. Blocks that are off count in neither `needs` nor `sends`.

An unfinished scenario can be saved but not turned on. `problems` has `{node?, code, field?, port?, warning?}`: `no_camera`, `no_event`, `not_an_event`, `event_inside`, `unreachable`, `empty`, `zone_many_cameras` (a zone needs a single camera), `bad_json` (the body of an `http` block), `event_off` (every block that could start it is off), `no_action`, `open_branch` (a warning).

## Calling an API

`core/internal/flows/api.go` builds the request, `API` in `app/flows.go` makes it.

- Tokens go into the address (escaped), parameter, header and field values, and the body. In JSON, `"{reply.id}"` between quotes is escaped text; without quotes, `{reply.id}` keeps its type (number, true, list, object; `null` when not known); `{picture}` is the picture as base64, in JSON only. `multi` sends it as the file `picture`. The host itself cannot hold a token.
- 2xx goes on as `yes`. Any other status, no connection and too slow an answer go on as `no`, with the reason in the step. The answer is kept either way, so the blocks after `no` can use `{reply.error.message}`. An error told with a 200 is found with `cond` (`left: reply`, `pick: success`).
- `pick` is a path into a JSON answer (`data.0.name`); a value that is not there is empty. At most 4000 characters are kept as `{reply}`.
- With no `limit` a call may take 20 s. A redirect to another host is not followed, so keys in headers stay where they were meant for.
- `GET` sends no body.
- Over `https` the certificate must be valid. `selfSigned` takes any, but then only a private, loopback or link-local address is connected to: on the internet somebody in between could read the keys.

## Being called

`core/internal/flows/call.go` finds the scenario, `app/flowcalls.go` listens.

- `http(s)://<this computer>:<port>/hook/<key>` with `GET`, `POST` or `PUT`. One port takes HTTP and HTTPS, told apart by the first byte. The certificate is self-signed, in `<data>/calls`.
- The port (8485, `flows.calls.set`) is open only while a scenario that is on has a `call` block right after Start. Only loopback, private and link-local callers are answered. From the internet: a tunnel or a reverse proxy that ends its own HTTPS and passes requests on to this address.
- `{data}` is the body, at most 256 KB, 4000 characters kept. A form, or the address's parameters when there is no body, becomes a JSON object. `pick` as for `http`.
- Answers: `202 {"ok":true,"started":n}` (`n` is 0 outside the hours or during the rest), `404` unknown key or scenario off, `405`, `413`, `503` while AI is paused.
- It runs once on each camera of the scenario, like `clock`.
- Turning such a scenario on needs `accept: true`; `sends` then holds `call`. The key is not written into a shared file; an imported or duplicated block gets a new one.

## Running Python

The code defines `run(data)`. `data` holds the `fields` (a value that is one token alone keeps its JSON type) and, with `picture`, the JPEG as bytes in `data["picture"]`. What it returns must fit JSON and is `{reply}` for later blocks; what it prints is the log. An exception, a time-out or a broken limit goes on as `no`. Values are never put into the code itself.

**Sandbox (macOS, `box_darwin.go`).** Everything is refused, then only this is allowed: reading Python and the packages of the block, reading and writing the block's own folder `<data>/python/blocks/<key>/files`, and one local port. No other files, Keychain, processes and their arguments, starting programs, system services, or machine code from its own folder. The folder stays between runs and is removed at the first start after its block is gone; it is **not encrypted**. Each time VNVR starts, a probe tries to break out before any code of the user runs; if one try succeeds, nothing runs.

**Internet (`proxy.go`).** The local port is a proxy for that one run, with a password. It lets HTTP and HTTPS through to `hosts` and their subdomains only, and never to a private, loopback or link-local address, judged by the address really connected to. Without `internet` there is no proxy. Code that ignores the proxy settings reaches nothing.

**Consent.** `python.agree` stores a hash of code, packages, `internet`, `hosts`, `picture` and the project (commit and sum); the core compares it before every run and every try. Any change to these asks again. Changing `fields` does not. An imported scenario, or one started over MCP, therefore runs no code nobody here has read. A restored backup does not bring the consents back (`consents` in `backup/service.go`). The editor points at suspicious signs (`ui/src/lib/flows/python.ts`): hidden characters, long encoded text, code made at run time, private places, sites not allowed. They help reading and **prove nothing**: code without a sign can still be harmful.

**The folder.** The code may write in `files` but not remove or replace that folder: a link in its place would open what it points at to the next run. The core also replaces a link it finds there.

**Installing.** Python comes from python-build-standalone on the user's click, checked against the SHA-256 in `manifest.json`. Packages come from pypi.org by name, ready-made (`--only-binary`), installed by pip inside the sandbox. VNVR does not judge what a package does.

**A project from GitHub (`repo.go`).** `repo` is `{name, commit, sum, ref?, dir?}`. `python.repo` takes the address of a public project, branch, tag, folder or file, downloads that one commit from codeload.github.com and shows the files; nothing runs. The scenario keeps the commit and the SHA-256 of all files kept. A new state comes in only when the user looks for it, sees what changed and confirms again. Links, machine code, compiled Python and code that is not UTF-8 are left out (`out`), since nobody could read what they do. In the sandbox the files can be read, not changed, and not loaded as machine code; they are checked against the sum once after each start. `python.install` gets a missing project by its commit and refuses other files. The folder used, and `src` in it, come first on the import path. `from vnvr import script` runs a file as a command: `script("cli.py", "arg")` gives what it printed, as a value when that is JSON. A script starts in the block's own folder, not in that of the project. `requirements.txt`, else `pyproject.toml`, fills in the packages. Limits: 30 MB download, 100 MB unpacked, 6000 files, 2 MB of `.py`. No private projects, submodules or LFS files.

**Limits.** 60 s unless `limit` is set, 1 GB memory, 500 MB folder, 1 MB result, the last 16 KB of the log, 2 at once, 30 packages, 30 sites, 50,000 bytes of code.

## Running

- 80 runs at once; more events are dropped. Of all their blocks 16 work at the same time, `wait` not counted. A run lasts at most 15 minutes plus what its blocks are set to take (`wait`, `limit`, `retry`).
- Turning a scenario off or removing it stops its runs under way, except those started by hand.
- A block that fails is told under the bell with a sound (`flowfails.go`): at once, then at most once an hour with the number of failures between, and once when it works again. `alarm` also tells every chat of the account `identity`, unless that service is what failed; the message names scenario, block and camera, not the reason. Runs by hand are not told.
- `busy` says what a new event on the same camera does during a run: skip, wait, or run too.
- Nothing starts while AI is paused, except `flows.run`.
- Detections come from the camera's own AI settings: a scenario adds no detector. The camera's alerts and the scenario both act on the same detection.
- A failed action is written in the history; the blocks after it still run.
- A step has `from` (the block before it), `data` (`camera`, `time`, `class`, `rule`, `person`, `plate`, `answer`, `reply`, `status`, and `text` for what was sent, each up to 300 characters; at an `http` or `call` block also `body`, all that came in, up to 16,000; never an address) and `picture: true` when it went on with one. Pictures of the last 20 runs stay in memory only, for `flows.picture`.
- `needs` tells what cameras lack: `ai`, `model`, `kind`, `rule`, `plates`, `people`, `camera`, or `module` (switched off for the whole computer, no `cam`).

## RPC (this computer only)

| Method | Params → result |
|---|---|
| `flows.list` | → `{flows: FlowState[], paused, sealed}`; `FlowState` is the flow with `problems`, `needs`, `sends`, `lastRun?`. The web interface gets a stand-in for `secret` and for headers, parameters and fields named like a key; sent back, it keeps the stored value |
| `flows.save` | `{flow, accept?}` → `FlowState`; no `id` makes a new one |
| `flows.turn` | `{id, on, accept?}` |
| `flows.remove` / `flows.runs` | `{id}` / `{id}` → `{runs}`, newest first |
| `flows.try` | `{flow, event?, answers?}` → `{steps}`: walks the drawing and does nothing |
| `flows.run` | `{flow, event?, cam?, plate?, data?, accept?, assume?}` → `{run}`: runs it once now on `cam`, on or off, saved or not. The blocks do their work for real. A `see` right after Start looks through the camera for up to 30 s and ends the run when it does not see the thing; `assume: true` takes it as seen. Any other event counts as having just happened. Refused at once when the camera's AI cannot see the thing |
| `flows.picture` | `{run, node}` → `{jpeg?}`: the picture the block went on with, at most 960 wide; none when no longer kept |
| `flows.send` | `{cfg, values?, cam?, accept: true}`: sends the request of an `http` block once, for real, with sample values by token (`reply` and `data` as JSON text) → `{status, body, cut?, ms, sentUrl, sentBody?}`, also for a 4xx or 5xx |
| `python.get` | `{cfg}` → `{supported, installed, ready, noProject?, agreed, version, size, state?, received?, total?, error?, detail?}` |
| `python.agree` | `{cfg, accept: true}`: the user has read this code → the same |
| `python.install` | `{cfg, accept: true}`: Python when missing, then the packages, in the background → the same |
| `python.repo` | `{key, url}`: downloads a project to look at → `{repo, file?, files: [{path, size, text?, out?}], packages?, skipped?}` |
| `python.files` | `{cfg}`: the files of its `repo` → the same |
| `python.try` | `{cfg, values?, cam?, accept: true}`: runs agreed code once → `{result?, log?, error?, ms}` |
| `flows.calls` | `{key?}` → `{port, addresses, open, wanted, error?: "busy", last?: {at, body}}`, `last` being the last call with this key since the start; tries again when the port was taken |
| `flows.calls.set` | `{port}` (1024–65535) → the same |
| `flows.stop` | `{run}`; what was already done stays done |
| `flows.speak` | `{text, volume, voice?, rate?}`: read it now on this computer. `{instead?}`: why the computer's own voice stood in (`key`, `nokey`, `service`) |
| `speech.get`, `speech.set` | `{voice, rate}` for the whole app |
| `speech.key.set` | `{service: azure\|google, key, region?, accept}`: tried, then kept in the vault; an empty key removes it |
| `speech.voices` | `{service}`: its voices for the app's language |

`accept: true` is required when a scenario that is on sends something out (`sends`: `ask`, `zalo`, `tele`, `zchat`, `hook`, `http`, `python`, `speak` with `remote` or an online voice), else `1200`. An AI provider a scenario asks cannot be removed. Notifications: `flows.changed {id}`, and `flows.progress {run, flow, cam, test?, node?, step?, end?, done?}` when a block begins (`node`), ends (`node`, `step`) and when the run is over (`end`).

## Accounts

- `zalo`, `tele` and `zchat` send from an account of Settings, Notifications (`notify.identity.*`, see `local-rpc.md`). `zchat` is Zalo Chat: a personal Zalo account, through the unofficial library zca-js.
- No `identity` (scenarios of older versions) means the single bot of that version, id `telegram` or `zalo`, and never another account. `zchat` needs one.
- A scenario can send even when the account's alerts are off. Removing an account in use needs `accept: true`; those blocks fail until another account is chosen.
- The UI chooses the account itself when there is exactly one of that provider.

## Sharing

A scenario is passed on as JSON: `{vnvr: "scenario", version: 1, name, icon, nodes, edges}`. Written and read by `ui/src/lib/flows/share.ts`, which knows for each block what a file may hold. Cameras, areas, people, vehicle groups, AI providers, accounts, chats, addresses and the rest of an API request (which may hold keys) belong to one computer: they are neither written nor read, so a file from a stranger cannot make a scenario send anything to an address of theirs, except through Python code that somebody here has read and agreed to. An imported scenario is off and not saved. The code of a `python` block goes along word for word, with its packages and sites, but typed values are left out and it gets a new `key`; it runs only after somebody here has agreed to it. A block of a newer VNVR is refused with that reason.

## Encryption

Settings whose key starts with `ai.` or `flows.` are stored with AES-GCM; the key `settings/key` is in the vault of the operating system and goes with VNVR backups. Older versions cannot read them. Model files are not encrypted.

## Tests

```bash
cd core && go test -race ./internal/flows ./internal/speech ./internal/pybox && go test -run 'Flow|Python' ./internal/app
cd core && VNVR_TEST_PYPI=1 go test -run PyPI ./internal/pybox   # installs from pypi.org
cd ui && pnpm vitest run src/lib/flows src/core/mock/flows.spec.ts
```

## Voices

`core/internal/speech`. A voice is `computer` (macOS `say`, Windows speech, Linux `spd-say`), `azure:<name>` or `google:<name>`, the last two with the user's own key. With no voice chosen it is Azure's Hoài My (`vi-VN-HoaiMyNeural`; English: Ava) once there is an Azure key, else `computer`. The sound comes as WAV; the last 24 sentences stay in memory. When the service fails, the computer's voice reads.

The voices Microsoft Edge reads pages with are the same ones, but that service is locked to Edge, so VNVR uses Azure Speech.

## Limits

- `speak` reads text only, not sound files. When neither an online voice nor one of the computer reads the language, the step fails and says so.
- `lying` goes by the shape of a person's box (at least as wide as tall), so sleeping in the area counts too. Measured with the rule at 5 s on the 70 clips of the UR Fall Detection Dataset: 24 of 30 falls reported, 0 of 24 everyday clips without lying, 2 of 16 where somebody lies down on purpose. The clips end about a second after the fall, so their last picture was held for 8 s; a real person moves, so expect other figures. It misses somebody lying towards the camera; the sample “filtered here” also asks every 10 minutes for that reason.
- `using_phone` needs two things at once: a phone inside a person's box, from any model that reports `phone`, and that person standing or sitting still in the area, for `seconds` (15). A step starts the time again, so carrying a phone past does not count. The phone may be hidden for up to 4 s; after a report, the same person is told again only once no phone was seen on them for 30 s. A phone seen lying somewhere with nobody for 5 s is left out; one put down in front of somebody who stays is not told apart from one in the hand. Measured on home videos of the Charades dataset (480p, at 15 s): 9 of 40 clips where somebody uses a phone for 15 s or longer were reported (8 of the 9 where the model saw the phone that long), 0 of 30 without a phone, 0 of 25 where somebody walks about holding one (the model saw it in only 9 of them, for about 2 s at most). The rule is only as good as the phone model: in most missed clips it saw the phone for less than 15 s.
- `left_zone` cannot tell the owner from a thief: only the `face` block can, when the face is clear. Vehicles parked close together may be mixed up. A vehicle that vanishes with nobody seen near it is not reported.
- The speakers of cameras, sirens and lights, counting and saving a clip are not blocks yet. A webhook can do them through another system.
- `python` runs on macOS only; on Windows and Linux there is no sandbox yet, so nothing runs. It speaks HTTP and HTTPS only, cannot start other programs (`ffmpeg`, browsers), and takes no package without a ready-made wheel.
- Zalo Chat has not been tried with a real account: signing in, sending, and how long a sign-in lasts.
- Whether a Zalo group can be linked depends on what Zalo allows its bots; it has not been tried with a real group.
- Speech on Windows and Linux is covered by unit tests only.
