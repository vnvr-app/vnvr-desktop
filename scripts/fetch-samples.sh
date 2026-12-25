#!/bin/sh
# Downloads the street videos used to test AI counting into core/third_party/samples/ (gitignored). They are public YouTube
# recordings of street cameras in Da Nang, used only to test on this machine:
# never commit or redistribute them. Needs yt-dlp and ffmpeg.
set -eu
cd "$(dirname "$0")/../core/third_party/samples"
get() { # name url from-to
	[ -f "$1.mp4" ] && { echo "$1.mp4: already here"; return; }
	yt-dlp --no-warnings -q -f 137 --download-sections "*$3" -o "$1.mp4" "$2"
	echo "$1.mp4: $2 [$3]"
}
GATE=https://www.youtube.com/watch?v=w6Z3JBviGz0   # school gate, 27/02/2026 13:40-15:40
PTZ=https://www.youtube.com/watch?v=-4BosXX6AUA    # PTZ street camera, 27/02/2026 13:38-15:38
get gate-20m "$GATE" 00:20:00-00:30:00
get gate-90m "$GATE" 01:30:00-01:40:00
get ptz-60m  "$PTZ"  01:00:00-01:10:00
get ptz-10m  "$PTZ"  00:10:00-00:20:00
