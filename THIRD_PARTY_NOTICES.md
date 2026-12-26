# Third-party software in VNVR Desktop

VNVR Desktop is licensed under the GNU Affero General Public License,
version 3 (`LICENSE`, `NOTICE`).
The installers also ship the programs and files below, each under its own
licence. `scripts/build-sidecars` copies this file into the app
(`VNVR.app/Contents/Resources/licenses/` on macOS, `licenses\` in the install
folder on Windows), next to FFmpeg's licence text and build notes.
`scripts/build-server.sh` puts the same files in the VNVR Server for Linux
(`/opt/vnvr/licenses/`), with FFmpeg built for Linux by the same script.

## FFmpeg (`ffmpeg`, `ffmpeg.exe`)

- Licence: GNU Lesser General Public License, version 2.1 or later (LGPL).
  Full text: `ffmpeg-LICENSE.txt`.
- Used by `vnvr-ai` to decode camera video. It runs as a separate program;
  VNVR does not link FFmpeg's libraries.
- Built from the unmodified FFmpeg source release pinned in
  `core/third_party/ffmpeg.lock`, without `--enable-gpl` or
  `--enable-nonfree`, by `scripts/build-ffmpeg`. `ffmpeg-configure.txt`
  gives the version, source URL, its SHA-256 and the exact configure line.
- Source: https://ffmpeg.org/releases/ (the file named in
  `ffmpeg-configure.txt`) and the build script at
  https://github.com/vnvr-app/vnvr-desktop. **Written offer:** for at least
  three years after we last ship a given version, we will provide the
  complete corresponding FFmpeg source for that version, and our build
  script, on request to the VNVR project (open an issue at
  https://github.com/vnvr-app/vnvr-desktop/issues), at no charge beyond the
  cost of delivery.
- You may replace `ffmpeg` with your own build of FFmpeg; `vnvr-ai` runs the
  `ffmpeg` beside it.
- FFmpeg is a trademark of Fabrice Bellard, originator of the FFmpeg project.

### dav1d (inside `ffmpeg`)

- Licence: BSD-2-Clause. Copyright (c) VideoLAN and dav1d authors. Full text:
  `ffmpeg-LICENSE.txt`.
- The AV1 decoder, linked statically into `ffmpeg`; built unmodified from the
  source pinned in `core/third_party/dav1d.lock`.
- https://code.videolan.org/videolan/dav1d

## go2rtc (`go2rtc`, `go2rtc.exe`)

- Licence: MIT. Copyright (c) Alexey Khit.
- https://github.com/AlexxIT/go2rtc (version pinned in
  `core/third_party/go2rtc.lock`).

## ONNX Runtime (`libonnxruntime.dylib`, `onnxruntime.dll`, `libonnxruntime.so`)

- Licence: MIT. Copyright (c) Microsoft Corporation.
- https://github.com/microsoft/onnxruntime (version pinned in
  `models/manifest.json`).

## YOLOX models (`yolox_nano.onnx`, `yolox_tiny.onnx`)

- Licence: Apache License 2.0. Copyright (c) Megvii Inc.
- https://github.com/Megvii-BaseDetection/YOLOX (release pinned in
  `models/manifest.json`).

## dahua-p2p (compiled into `vnvr-core`)

- Licence: MIT. Copyright (c) 2022 Alexey Khit, (c) 2026 Juan Ignacio
  Donoso. See `core/third_party/dahua-p2p/LICENSE`.

## MIT License (go2rtc, ONNX Runtime, dahua-p2p)

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.

## Face models (`face_detection_yunet_2023mar.onnx`, `face_recognition_sface_2021dec_int8bq.onnx`)

- https://github.com/opencv/opencv_zoo (commit pinned in `models/manifest.json`)
- YuNet: MIT License, Copyright (c) 2020 Shiqi Yu
- SFace: Apache License 2.0, contributed by Yaoyao Zhong; block-quantised by
  OpenCV. The licence text is the one below.

```
MIT License

Copyright (c) 2020 Shiqi Yu <shiqi.yu@gmail.com>

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Apache License 2.0 (YOLOX and SFace models)

The text is in `LICENSES/Apache-2.0.txt` in the VNVR Desktop repository and at
https://www.apache.org/licenses/LICENSE-2.0.
