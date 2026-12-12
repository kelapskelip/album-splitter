# album-splitter

Between one song and the next there is a breath of quiet. On a full-album file — an hour of music in a single MP4 — that breath is the only seam showing where a track ends. This program listens for those seams and cuts along them, so the hour comes back as a folder of separate songs.

It does not guess titles. You bring the list of songs, in order; it brings the timings.

## The seams between songs

The simplest run needs the album and the list:

```sh
./album-splitter --input ajeng-full-album.mp4 --songs songs.txt --output-dir ajeng-tracks
```

`songs.txt` is one title per line, in the order they play. Numbering is stripped if you paste a numbered list, and blank lines are ignored:

```text
DAHLIA
TAK SANGGUP LAGI
100% CINTAKU
TERBELAH JADI DUA
```

The program scans the audio with ffmpeg's `silencedetect`, looking for quiet stretches of at least a second below -30 dB. The first track starts at 0:00 and every later track starts where a gap ends and the music returns. Before cutting anything it prints what it found, so the timings can be checked against the album:

```text
Input: ajeng-full-album.mp4 (1:25:59, 14 tracks)
  01  00:00  DAHLIA
  02  04:32  TAK SANGGUP LAGI
  03  10:27  100% CINTAKU
```

A compilation usually holds more quiet stretches than it has songs — a soft intro, a held note, a breakdown. When there are more candidate gaps than splits needed, the longest gaps win, because the pause between two songs is normally the longest quiet stretch around it. When there are fewer gaps than splits, the program stops and says so. It will not invent boundaries to make the count come out right.

## When you already know the timings

If the track starts are known — from a video description, say — hand them over and detection is skipped entirely:

```sh
./album-splitter --input ajeng-full-album.mp4 --timestamps times.txt --output-dir ajeng-tracks
```

```text
00:00 DAHLIA
04:32 TAK SANGGUP LAGI
10:27 100% CINTAKU
1:04:01 PERCERAIAN LARA
```

Titles come from this file, so `--songs` can be left out. Giving both is allowed; the counts must agree, and the titles from `--songs` are used.

This is also the way out when detection fails. If an album is mixed loud and the gaps never fall below the threshold, either raise `--silence-db` (try `-25`) and shorten `--min-gap`, or write the timings down once and stop arguing with the audio.

## What lands in the output folder

One file per song, numbered so the album order survives any file manager:

```text
01 - DAHLIA.mp3
02 - TAK SANGGUP LAGI.mp3
03 - 100% CINTAKU.mp3
```

Each track runs from its own start to the next track's start, and the last one runs to the end of the input — so the pause after a song stays at the end of that song's file, the way it sits on the album. The audio is re-encoded rather than stream-copied, which puts every cut exactly on the requested second instead of the nearest frame boundary. MP3 at 192k is the default; `--format m4a` writes AAC at 192k instead.

Title and track number (`3/14`) are written into every file's metadata, and `--artist "AJENG FEBRIA"` adds the artist. The run ends with a table of starts, lengths, and sizes, and each file's duration is verified against the segment it was cut from. Existing files stop the run unless `--overwrite` is given, and that check happens before anything is written.

## Flags

- `--input` — required. The album file, audio or video; only its audio is used, and it is never modified.
- `--songs` — the title list, one per line. Required unless `--timestamps` is given.
- `--timestamps` — manual track starts, `mm:ss TITLE` or `h:mm:ss TITLE` per line. Skips silence detection.
- `--output-dir` — where the tracks go, created if needed. Defaults to `out`.
- `--artist` — written into the metadata of every track.
- `--format` — `mp3` (default) or `m4a`, both at 192k.
- `--silence-db` — how quiet a gap must be to count, in dB. Defaults to `-30`.
- `--min-gap` — how long a gap must last, in seconds. Defaults to `1.0`.
- `--overwrite` — replace track files that already exist.

## Getting a copy

Binaries for Linux, Windows, and macOS are on the [Releases page](https://github.com/kelapskelip/album-splitter/releases) — download the one for your system, make it executable on Linux or macOS with `chmod +x album-splitter-*`, and run it. FFmpeg still has to be installed separately; it does the listening and the cutting.

To build from source instead, with Go installed:

```sh
go build -o album-splitter .
```

## Licence

MIT. See [LICENSE](LICENSE).
