**English** · [Tiếng Việt](release.vi.md)

# Packaging and releasing

Installers: **Windows** NSIS `.exe` (x64), **macOS** `.app` + `.dmg` (Apple Silicon and Intel).
The workflow `.github/workflows/release.yml` runs when a `v*` tag is pushed (the tag must match `version` in
`ui/src-tauri/tauri.conf.json`) or by hand (*Run workflow*). The results are in the run's *Artifacts*:
`vnvr-windows_amd64`, `vnvr-darwin_arm64`, `vnvr-darwin_amd64`, each with `SHA256SUMS-*.txt`.
A run from a tag also has a `publish` job that creates a **draft** GitHub Release with every installer, the update
packages and `latest.json` (see [Automatic updates](#automatic-updates)); a manual run has artifacts only.

### Where it builds

The public repository builds on GitHub-hosted runners. A tag push uses them as is.
For a manual run the workflow's default is `local` (the maintainers' own self-hosted runners), so
pass both options:

```sh
gh workflow run release.yml --ref v0.2.0 -f mac=github -f windows=github    # release
gh workflow run release.yml --ref <branch> -f mac=github -f windows=github  # test build, artifacts only
```

- A manual run with `--ref <tag>` also makes the draft Release and `latest.json`, exactly like a tag push.
- The Windows ffmpeg is cross-compiled with mingw-w64 on `ubuntu-latest`. It is cached, so it is usually not rebuilt.
- The workflow sets the addresses of VNVR's servers (`VNVR_RELAY_URL`, `VNVR_API_URL`) for official builds. **A
  fork must remove or replace these two values**, along with the update endpoints and the public key in
  `ui/src-tauri/tauri.conf.json`.

## Packaging on your computer

```sh
cd ui
pnpm install
pnpm sidecars                       # = go -C ../scripts/build-sidecars run .  (this computer)
pnpm bundle --bundles app,dmg       # macOS
pnpm bundle --bundles nsis          # Windows
```

Building for another target: `go -C scripts/build-sidecars run . -target darwin_amd64`, then
`pnpm bundle --target x86_64-apple-darwin --bundles app,dmg`.
The output is in `ui/src-tauri/target/[<triple>/]release/bundle/`.

### The Windows installer on a Mac

Use it when you have no Windows computer to build on:

```sh
brew install llvm lld makensis nasm mingw-w64
cargo install --locked cargo-xwin
rustup target add x86_64-pc-windows-msvc
XWIN_ACCEPT_LICENSE=1 scripts/build-windows-on-mac.sh
```

- `XWIN_ACCEPT_LICENSE=1` means you accept Microsoft's licence for the Windows SDK and CRT; `cargo-xwin`
  downloads them once (about 600 MB). The whole process needs about 6 GB free.
- Tauri treats this cross-build as experimental. The installer cannot run on a Mac and is not signed, so **you
  must try it on a real Windows computer before releasing it**.
- By default the script only makes the installer. For the `.sig` files of automatic updates, set
  `TAURI_SIGNING_PRIVATE_KEY` (and its password) and add `--config src-tauri/tauri.updater.conf.json`.
  Authenticode signing is not possible this way.

### VNVR Server packages for Linux on a Mac

```sh
colima start
scripts/build-server-on-mac.sh            # amd64 and arm64, or one of them
```

Writes `.deb`, `tar.gz` and `SHA256SUMS-server.txt` to `dist/server/packages/`. Only ffmpeg is
compiled in a container (Ubuntu 22.04) and is kept until its pins change. No GitHub-hosted runner is
needed, unlike the `server.yml` workflow, which also makes the Docker image and publishes only when
started with `publish` from a version tag. Official builds set `VNVR_API_URL` and `VNVR_RELAY_URL`.
Install a package on Linux before publishing it.

## Sidecars: `vnvr-core`, `vnvr-ai`, `go2rtc`, ffmpeg

`scripts/build-sidecars` builds `vnvr-core` (pure Go, `CGO_ENABLED=0`, except macOS: cgo is on because the secret
store is the login Keychain (`core/internal/vault/keychain_darwin.go`), so the macOS core must be built on a Mac; the
version comes from `tauri.conf.json`), calls `scripts/fetch-go2rtc` to download the go2rtc release pinned in
`core/third_party/go2rtc.lock` and **checks its SHA-256** (a mismatch stops and writes nothing), then puts both in
`ui/src-tauri/binaries/<name>-<rust triple>[.exe]` (not committed).

`bundle.externalBin` is used instead of `resources` because:

- Tauri places externalBin **next to the app's executable** (`VNVR.app/Contents/MacOS/`, the install folder on
  Windows). That is exactly where `vnvr-core` looks for go2rtc (`stream.DefaultBinary`) and where the app shell looks
  for `vnvr-core`, with no extra path options.
- When signing on macOS, Tauri also signs externalBin (hardened runtime), so notarization passes; binaries in
  `Resources` would have to be signed separately.

### AI: `vnvr-ai`, ffmpeg, models, ONNX Runtime

`build-sidecars` also prepares everything AI needs, so AI works without downloading anything (good for LAN-only sites):

- `vnvr-ai`: built from `core/cmd/vnvr-ai` (pure Go, `CGO_ENABLED=0`; ONNX Runtime is loaded at run time) →
  externalBin, next to `vnvr-core` (where `ai.DefaultBinary` looks).
- ffmpeg for `vnvr-ai` → externalBin, next to `vnvr-ai` (where `pipeline.FindFFmpeg` looks first). Taken in this
  order: the `-ffmpeg <path>` option, then `core/third_party/bin/<target>/ffmpeg[.exe]`. **Releases run
  `build-sidecars -release`**: only the LGPL ffmpeg made by `scripts/build-ffmpeg` is accepted (see below), and
  without it the build stops. Without `-release`, when building for this computer and no LGPL build exists, the ffmpeg
  on PATH is used with a warning; Homebrew's ffmpeg is GPL and needs libraries only the build machine has, so it is
  for local testing only.
- YOLOX models and the ONNX Runtime library: `scripts/fetch-ai` is called (SHA-256 checked, skipped if present), the
  models are copied to `ui/src-tauri/ai/` (cleared first, not committed) and packaged with `bundle.resources` `ai/*`:
  `Contents/Resources/ai/` on macOS, `ai\` next to the executable on Windows. The ONNX Runtime library ships with the
  models on Windows; on macOS it goes to `ui/src-tauri/ai-runtime/` and then `Contents/Frameworks/`
  (`bundle.macOS.frameworks`), where Tauri signs it with the app: a dylib in `Resources` is not signed and the hardened
  runtime refuses to load it. `vnvr-ai` and `vnvr-core` look in these places (`assets.Dirs`, `assets.LibDirs`), so no
  path options are needed and the core does not download them again.
- `ui/src-tauri/entitlements.plist` (`bundle.macOS.entitlements`) enables
  `com.apple.security.cs.disable-library-validation`: test builds are ad-hoc signed with no Team ID, and without it
  `vnvr-ai` cannot load ONNX Runtime. A Developer ID build could drop this entitlement once the library is signed with
  the same Team ID.

- Licence notices: `THIRD_PARTY_NOTICES.md` at the repository root, plus `ffmpeg-LICENSE.txt` and
  `ffmpeg-configure.txt` of the LGPL ffmpeg, are copied to `ui/src-tauri/licenses/` (cleared first, not committed)
  and packaged with `bundle.resources` `licenses/*`: `Contents/Resources/licenses/` on macOS, `licenses\` in the
  install folder on Windows.

#### LGPL ffmpeg: `scripts/build-ffmpeg`

```sh
go -C scripts/build-ffmpeg run .                          # this computer
go -C scripts/build-ffmpeg run . -target darwin_amd64     # on a Mac, needs nasm (brew install nasm)
go -C scripts/build-ffmpeg run . -target windows_amd64    # on Linux/macOS, needs mingw-w64 and nasm
go -C scripts/build-ffmpeg run . -print-configure         # only print the configure flags
# every target also needs pkg-config and python3 (brew install pkgconf; apt install pkg-config python3-venv)
```

- Downloads the FFmpeg source pinned in `core/third_party/ffmpeg.lock` (version, `.tar.gz` URL, SHA-256) and dav1d
  pinned in `dav1d.lock` (AV1 decoding, BSD-2-Clause, linked statically), **checks SHA-256** and stops on a mismatch.
  The source is kept in `core/third_party/build/` (not committed) for next time; the build tree is remade each time.
  `-archive <file>` uses an existing tarball (still checked).
- Configuration (function `configureArgs`): no `--enable-gpl`/`--enable-nonfree`/`--enable-version3`,
  `--disable-everything --disable-autodetect`, static, no external libraries, only what `pipeline.FFmpegArgs` uses
  (fragmented MP4/RTSP/HTTP/MKV in; H.264, H.265, MJPEG; `fps`, `scale`; PPM through `image2pipe` out), plus
  VideoToolbox (macOS) or D3D11VA/DXVA2 (Windows). After configure, the script reads `FFMPEG_LICENSE` in `config.h`
  and stops if it is not LGPL. To change the configuration, edit this function and run
  `go test ./core/internal/ai/...` again with the new build (see below).
- Output in `core/third_party/bin/<target>/` (not committed): `ffmpeg[.exe]`, `ffmpeg[.exe].sha256`,
  `ffmpeg-LICENSE.txt` (FFmpeg's `LICENSE.md` and `COPYING.LGPLv2.1`), `ffmpeg-configure.txt` (version, source URL
  and SHA-256, configure line). On macOS the script checks that `otool -L` shows only system libraries; a build for
  this computer is also run with `ffmpeg -buildconf` and `ffmpeg -L`.
- Checking a new build with `vnvr-ai`: `VNVR_TEST_FFMPEG=core/third_party/bin/<target>/ffmpeg go test ./core/internal/ai/pipeline/`
  (the ffmpeg on PATH is only used to make test video with libx264/libx265).
- CI: the `ffmpeg` job in `release.yml` builds three targets (darwin_arm64 and darwin_amd64 on `macos-latest`,
  windows_amd64 cross-compiled with mingw-w64 on `ubuntu-latest`), cached on `ffmpeg.lock`, `dav1d.lock` and
  `scripts/build-ffmpeg/*.go`, and passes them to the `bundle` job as the artifact `ffmpeg-<target>`.
- Upgrading FFmpeg: a separate PR that edits `version`, `url`, `sha256` in `ffmpeg.lock` (verify the tarball's `.asc`
  signature with the FFmpeg release key before taking the SHA-256).

**LGPL obligations** when releasing: ffmpeg is a separate program, not linked into VNVR code; the app ships its
licence (`licenses/ffmpeg-LICENSE.txt`), how it was built (`licenses/ffmpeg-configure.txt`) and the offer to provide
the source (`THIRD_PARTY_NOTICES.md`). Keep the source tarball of every released version (ffmpeg.org keeps them for a
long time, but store a copy in a GitHub Release or the project's archive) to honour the offer for three years.

`externalBin` is in `ui/src-tauri/tauri.bundle.conf.json`, loaded only when packaging (`pnpm bundle`). `tauri dev`,
`cargo check` and ordinary CI need no binaries.

## Windows: the `vnvr-core` service

The NSIS installer installs **for the whole machine** (`perMachine`, needs admin rights, into `Program Files\VNVR`).
The hook `ui/src-tauri/windows/hooks.nsh` calls `vnvr-core.exe service install`
(`core/cmd/vnvr-core/service_windows.go`). It runs in the elevated process **of the person installing**, so it gets:

- the installer's SID → `--allow-sid` (may open the pipe `\\.\pipe\vnvr-core` and read `core.token`);
- the installer's `%LOCALAPPDATA%\VNVR` → `--data-dir` (where the app reads the token);
- the installer's Videos folder + `\VNVR` → `--media-dir` (clips and snapshots).

The service is named `vnvr-core`, starts automatically, runs as the virtual account `NT SERVICE\vnvr-core`, and
restarts 10 seconds after a failure, at most 3 times per hour. The virtual account gets
Modify rights on those two folders. The log is at `%LOCALAPPDATA%\VNVR\logs\core.log`.

Upgrade: the hook stops the service before copying files, then reconfigures and restarts it. Uninstall: stops and
removes the service (user data is kept).

Limitation: the service is tied to **one** user (the installer). If a standard user installs with another admin
account (UAC asks for the admin password), the service is tied to that admin account; then reinstall from the user's
own admin account, or run
`"C:\Program Files\VNVR\vnvr-core.exe" service install --allow-sid <SID> --data-dir <...> --media-dir <...>`.

There is no MSI: WiX cannot run the NSIS hook, and an MSI custom action runs as SYSTEM and so does not know the
installer's SID or folders. An MSI would need its own custom action.

## macOS: the app runs the core itself

There is no service. On opening, the app shell (`ui/src-tauri/src/core_link.rs`) tries to connect to a running core
as before; if there is none and the bundle has `vnvr-core` next to the executable, the app runs it as a child process
with `--data-dir ~/Library/Application Support/VNVR --log-file`, waits up to 20 seconds for the socket, and sends it
SIGTERM when the app quits. In development (`tauri dev`) there is no `vnvr-core` next to the executable, so a core
started by hand is used as before. Log: `~/Library/Application Support/VNVR/logs/core.log`.

## Development builds on macOS: a stable signature for the Keychain

The core keeps secrets (device passwords, the Hub key...) in the encrypted file store `<data-dir>/vault/sealed/`,
locked with **one** Keychain item (service `app.vnvr.core`, account `vault-key`;
`core/internal/vault/keychain_darwin.go`).

The Keychain ties an item to the **designated requirement** of the program that created it: with a signature that has a
Team ID it is the identifier (`vnvr-core`) + Team ID, so every build with the same Team ID reads it without asking; a
program without a Team ID is tied to that exact build (cdhash), so macOS asks again after every rebuild.

`scripts/macos/build-core.sh [output]` builds the core and signs it with, in order:

1. An **Apple Development** certificate on the machine (or `VNVR_SIGN_IDENTITY`): it has a Team ID; click *Always
   Allow* once and later builds do not ask. A free Apple account in Xcode can also create this certificate.
2. The self-signed certificate "VNVR Dev" (`scripts/macos/dev-cert.sh`): it only keeps the identifier `app.vnvr.core`;
   **the Keychain still asks after every build** because there is no Team ID.
3. No signature.

**Packaging the whole app locally** (`tauri build`): Tauri re-signs everything ad-hoc (`signingIdentity: "-"`),
overwriting the core's signature, so the Keychain asks again after every core change and the core waits and does not
finish starting. After building, run `scripts/macos/sign-app.sh <path to VNVR.app>`.

Do not use a Developer ID certificate for development builds: it is for releases (signed and notarized in CI). Users
only see releases, so they are not affected.

## Code signing (optional)

Signing steps run only when their secrets exist (*Settings → Secrets and variables → Actions*). Without secrets the
installers are still built but **unsigned** (macOS ad-hoc), and Windows SmartScreen and macOS Gatekeeper will warn.
The repository contains no certificate.

### Windows (Authenticode)

| Secret | Content |
|---|---|
| `WINDOWS_CERT_PFX` | the `.pfx` file, base64 encoded (`base64 -i cert.pfx \| pbcopy`) |
| `WINDOWS_CERT_PASSWORD` | password of the `.pfx` file |

Variable (*Variables*, optional): `WINDOWS_TIMESTAMP_URL`, default `http://timestamp.digicert.com`.
The workflow imports the certificate into the runner's store, signs `vnvr-core.exe` and `go2rtc.exe` with `signtool`
(SHA-256, timestamped), then lets Tauri sign `vnvr-desktop.exe` and the installer with the same thumbprint.
For a certificate held in an HSM or cloud signing service (required for OV/EV certificates issued after 2023), replace
this step with `bundle.windows.signCommand` in a separate config file.

### macOS (Developer ID + notarization)

| Secret | Content |
|---|---|
| `APPLE_CERTIFICATE` | the *Developer ID Application* certificate exported as `.p12`, base64 encoded |
| `APPLE_CERTIFICATE_PASSWORD` | password of the `.p12` |
| `APPLE_SIGNING_IDENTITY` | optional, for example `Developer ID Application: Name (TEAMID)` |
| `APPLE_ID` | Apple ID used for notarization |
| `APPLE_PASSWORD` | app-specific password of that Apple ID |
| `APPLE_TEAM_ID` | Team ID |

With only the first three secrets the app is signed but not notarized. With all six, Tauri signs the app and
sidecars, then notarizes and staples.

**A macOS release must be signed with Developer ID and notarized, with all six secrets.** An ad-hoc build makes macOS
ask for the login password for the Keychain after every install and update; a signed but not notarized build is
blocked by Gatekeeper when downloaded ("cannot verify the developer"). The step *Check macOS signature and
notarization* checks that `vnvr-core` has a Team ID and the identifier `vnvr-core`, and that `VNVR.app` has a
notarization ticket (`xcrun stapler validate`): a tag build missing either fails, a test build only warns. Do not
rename the `vnvr-core` sidecar or change the signing Team ID: the Keychain would treat the new version as a different
program and ask again.

Export the certificate on a Mac (Keychain Access → *My Certificates* → right-click "Developer ID Application: …" →
*Export* → `.p12` with a password), then:

```bash
base64 -i DeveloperID.p12 | gh secret set APPLE_CERTIFICATE
gh secret set APPLE_CERTIFICATE_PASSWORD
gh secret set APPLE_SIGNING_IDENTITY --body "Developer ID Application: <Name> (<TEAMID>)"
gh secret set APPLE_ID          # email of the Apple Developer account
gh secret set APPLE_PASSWORD    # app-specific password: account.apple.com → Sign-In and Security
gh secret set APPLE_TEAM_ID --body <TEAMID>   # Team ID of the Developer ID certificate
```

## Automatic updates

The app checks for new versions with `tauri-plugin-updater`, asking two endpoints in order
(`plugins.updater.endpoints`):

1. `https://api.vnvr.app/desktop/update/{{target}}-{{arch}}/{{current_version}}` (e.g.
   `.../darwin-aarch64/0.1.0`): the VNVR update API (a separate service, not in this repository). It reads the `latest.json` of the
   newest Release in `vnvr-desktop`, returns `204` when there is no new version (or it is paused or blocked by the
   switch in KV), and `200` with the manifest of that platform when there is. When GitHub fails it uses the last good
   manifest saved in KV.
2. `https://github.com/vnvr-app/vnvr-desktop/releases/latest/download/latest.json` (fallback): the newest Release of
   the public repository `vnvr-app/vnvr-desktop`. It is asked only when the API has a
   network error, returns an error code (e.g. `503` when the Worker has no manifest yet) or takes more than 15 seconds
   (`CHECK_TIMEOUT` in `updates.rs`; package downloads have no time limit). When the API returns `204` the app does
   **not** ask GitHub: the API's pause switch really works.

The app downloads the package from the URL in the manifest and **verifies its minisign signature with the public key
in `ui/src-tauri/tauri.conf.json`** before installing. A package not signed with that key is never installed, so a
taken-over endpoint cannot install a fake version. Note: if an endpoint returns `200` with something that is not JSON
(e.g. a public Wi-Fi sign-in page) the plugin stops and does not ask the fallback.

### Creating the key pair (once)

> The public key in `tauri.conf.json` is VNVR's. A fork must generate its own pair. After changing the key, installed
> versions can no longer update.

```sh
cd ui
pnpm tauri signer generate -w ~/.tauri/vnvr-updater.key
```

The command asks for a password (set one), then creates `vnvr-updater.key` (private key) and `vnvr-updater.key.pub`
(public key).

- **Private key and password:** keep them in a password manager (with an offline backup), then delete them from the
  machine if you do not sign by hand. **If the key is lost, installed copies receive no more updates**: a new version
  with a new public key has to be released and users install it by hand. Never commit the private key.
- **Public key:** paste the content of `vnvr-updater.key.pub` (one base64 line) into `plugins.updater.pubkey` in
  `ui/src-tauri/tauri.conf.json`, then commit.

### Secrets on GitHub

*Settings → Secrets and variables → Actions → New repository secret*:

| Secret | Content |
|---|---|
| `TAURI_SIGNING_PRIVATE_KEY` | the whole content of `vnvr-updater.key` |
| `TAURI_SIGNING_PRIVATE_KEY_PASSWORD` | the password you set (leave empty if none) |
| `RELEASE_REPO_TOKEN` | fine-grained token, *Repository access* only `vnvr-app/vnvr-desktop`, permission *Contents: Read and write* (required by the `publish` job) |

Creating `RELEASE_REPO_TOKEN`: <https://github.com/settings/personal-access-tokens/new> → *Resource owner*
`vnvr-app` → *Only select repositories* `vnvr-desktop` → *Repository permissions → Contents: Read and write*
(Metadata: Read turns on by itself) → set an expiry → *Generate token*. If the organization requires token approval,
an owner of `vnvr-app` approves it under *Organization settings → Personal access tokens → Pending requests*. Then
save it in the source repository (the command prompts for the value, keeping the token out of shell history):

```sh
gh secret set RELEASE_REPO_TOKEN -R <owner>/<source-repo>
```

The `publish` job puts the draft Release on `vnvr-app/vnvr-desktop` (change it with the repository variable
`RELEASE_REPO`). `GITHUB_TOKEN` cannot write to another repository, hence `RELEASE_REPO_TOKEN`; without it the job
fails. Fine-grained tokens expire: schedule its replacement. The tag in `vnvr-desktop` is created on that repository's
`main` branch when you click *Publish*.

Without `TAURI_SIGNING_PRIVATE_KEY` the workflow still builds installers, with no update package and no `latest.json`
(the app does not see that version). With the secret but a placeholder `pubkey`, the workflow fails. With the secret,
the workflow adds `src-tauri/tauri.updater.conf.json` (`createUpdaterArtifacts`) to the build command, so local
packaging needs no key.

### Releasing an update

1. Raise `version` in `ui/src-tauri/tauri.conf.json` (e.g. `0.2.0`; `vnvr-core` takes the same number).
2. Release notes (shown in the app's update dialog): create `docs/release-notes/v0.2.0.md`, or write them in an
   annotated tag.
3. `git tag -a v0.2.0 -m "VNVR 0.2.0" && git push origin v0.2.0`.
4. The workflow builds the three installers, signs the update packages (`VNVR_<ver>_aarch64.app.tar.gz`,
   `VNVR_<ver>_x64.app.tar.gz`, `VNVR_<ver>_x64-setup.exe`, each with a `.sig`), runs
   `ui/scripts/updater-manifest.mjs` to create `latest.json`, then creates the **draft Release**.
5. Check the draft Release in `vnvr-app/vnvr-desktop` (install it if you can), then click **Publish release**. From
   then on users' apps see the new version (at start-up if automatic checking is on, or with *Check for updates*).
   Only the *latest* Release (not a draft, not a pre-release) counts; that is the stable channel.

Withdrawing a bad version: turn that Release back into a draft or pre-release; `latest` returns to the previous one.
Machines that already updated do not downgrade: release a fix with a higher version number.

### What the app does when updating

- **Asks first:** a dialog with the version, release notes, *Install and restart* / *Later*. If this computer is
  recording, it says recording will pause.
- **Windows:** the plugin runs the NSIS installer in `passive` mode (UAC asks for admin rights) and quits the app. The
  hook stops the `vnvr-core` service (the core stops go2rtc and vnvr-ai), stops any go2rtc/vnvr-ai left in the install
  folder, copies files, registers and restarts the service, then reopens the app.
- **macOS:** only after downloading and verifying the signature does it stop the core (including a LaunchAgent core or
  one kept running because it is recording), copy the current `VNVR.app` and `core.db` to
  `~/Library/Application Support/VNVR/updates/previous`, replace the bundle and restart; the new app runs the new core.
- **After reopening:** the app waits up to 30 seconds for the core to answer `hello` with the new version. On success
  it reports the new version and deletes the copy. Otherwise it shows *The update did not finish*: on macOS with
  **Go back to version …** (restores the old app and database, losing changes made since the update; the next
  automatic check skips the bad version), on Windows with buttons for the release page and the log folder (the plugin
  keeps no old installer, and reinstalling the service needs admin rights).

### Testing an update locally (no real key needed)

Create a test key outside the repository and build two versions pointing to a server on `127.0.0.1`:

```sh
cd ui
pnpm tauri signer generate --ci -w /tmp/vnvr-test.key -p test
# /tmp/e2e.conf.json:
# {"plugins":{"updater":{"pubkey":"<content of /tmp/vnvr-test.key.pub>",
#   "endpoints":["http://127.0.0.1:8787/latest.json"],"dangerousInsecureTransportProtocol":true}}}
CI=true pnpm bundle --bundles app --config /tmp/e2e.conf.json            # version 0.1.0; copy VNVR.app elsewhere
go -C ../scripts/build-sidecars run . -version 0.2.0
export TAURI_SIGNING_PRIVATE_KEY="$(cat /tmp/vnvr-test.key)" TAURI_SIGNING_PRIVATE_KEY_PASSWORD=test
CI=true pnpm bundle --bundles app --config /tmp/e2e.conf.json \
  --config '{"version":"0.2.0","bundle":{"createUpdaterArtifacts":true}}'
# rename src-tauri/target/release/bundle/macos/VNVR.app.tar.gz(.sig) to VNVR_0.2.0_aarch64.app.tar.gz(.sig)
# in one folder, then:
node scripts/updater-manifest.mjs --dir <folder> --version 0.2.0 --base-url http://127.0.0.1:8787 --out <folder>/latest.json
python3 -m http.server 8787 --bind 127.0.0.1 -d <folder>
```

Run version 0.1.0 with `VNVR_DATA_DIR=<test folder>` so real data is not touched, and go to *Settings → About →
Check for updates*.
