# Third-party binaries

`go2rtc.lock` pins the go2rtc sidecar (version, asset, SHA-256 per target).
Fetch and verify the binary for this machine, or for a target:

```sh
go -C scripts/fetch-go2rtc run .                        # this GOOS/GOARCH
go -C scripts/fetch-go2rtc run . -target windows_amd64
go -C scripts/fetch-go2rtc run . -all
```

It lands in `core/third_party/bin/<goos>_<goarch>/go2rtc[.exe]` (gitignored).
A digest mismatch stops the script and writes nothing. The integration test
in `core/internal/stream` uses this binary and is skipped when it is missing.

For packaging, `scripts/build-sidecars` runs this fetch for the target and
copies go2rtc next to a freshly built `vnvr-core` in `ui/src-tauri/binaries/`
(see `docs/release.md`).

## vnvr-ai models and ONNX Runtime

`models/manifest.json` pins the detection models (each with its licence) and the ONNX Runtime shared library per target. Fetch and verify
them for this machine:

```sh
go -C scripts/fetch-ai run .
```

Models land in `core/third_party/models/`, the runtime in
`core/third_party/bin/<goos>_<goarch>/` (both gitignored); `vnvr-ai` finds
them there when run from the repository. `scripts/build-sidecars` also copies
them into the desktop bundle (`docs/release.md`). Tests that need them read
`VNVR_ORT_LIB` and `VNVR_AI_MODELS` and are skipped otherwise. `vnvr-ai`
also needs `ffmpeg` (below).

## ffmpeg (LGPL) for vnvr-ai

`ffmpeg.lock` pins the FFmpeg source release (version, `.tar.gz` URL,
SHA-256). `scripts/build-ffmpeg` downloads and verifies it (a mismatch stops
the script), then builds a minimal static ffmpeg without `--enable-gpl` or
`--enable-nonfree`, with only what `vnvr-ai` uses:

```sh
go -C scripts/build-ffmpeg run .                        # this Mac
go -C scripts/build-ffmpeg run . -target darwin_amd64   # needs nasm
go -C scripts/build-ffmpeg run . -target windows_amd64  # needs mingw-w64 and nasm (Linux or macOS)
```

It writes `core/third_party/bin/<goos>_<goarch>/ffmpeg[.exe]` with
`ffmpeg[.exe].sha256`, `ffmpeg-LICENSE.txt` and `ffmpeg-configure.txt` (the
LGPL notice: source URL, digest, configure line), all gitignored; the source
and build tree stay in `core/third_party/build/` (gitignored). `vnvr-ai` finds
this ffmpeg when run from the repository (`pipeline.FindFFmpeg`), and
`scripts/build-sidecars -release` ships only this build. The pipeline tests
use it when `VNVR_TEST_FFMPEG` points at it.

