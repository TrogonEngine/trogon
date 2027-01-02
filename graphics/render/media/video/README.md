# Playing MP4 and WebM

Use `video.OpenCompressed(ctx, path)` for local files. The default build
uses `ffprobe` and `ffmpeg` on PATH. `video.Open(reader, size)` also
supports MP4 and WebM from a package or other seekable asset when built
with `-tags trogon_gstreamer`. That tag selects GStreamer for local files
too. The Go packages build with `CGO_ENABLED=0`.

## Build the optional GStreamer helper

Use a C compiler, pkg-config and the GStreamer 1.x app and video development
libraries. Run these commands from the root of the Trogon Go module on
Linux. Set `tools` to a local directory where you keep the executable.

```sh
tools="$(mktemp -d)"
cc -std=c11 -O2 graphics/render/media/video/tools/gstreamer.c \
  -o "$tools/trogon-gstreamer" \
  $(pkg-config --cflags --libs gstreamer-app-1.0 gstreamer-video-1.0)
TROGON_GSTREAMER_HELPER="$tools/trogon-gstreamer" \
  ../forks/trogon-go/trogon/go test -count=1 -tags trogon_gstreamer ./graphics/render/media/video
```

Build the player with the same Go tag. Ship `trogon-gstreamer` alongside
the player and include the GStreamer runtime with the QuickTime and
Matroska demuxers, video conversion and a decoder for each codec you use.
The tests use FFmpeg to create sample files. GStreamer playback runs
without FFmpeg.

The decoder checks an explicit absolute path in `TROGON_GSTREAMER_HELPER`
first. An invalid override returns an error. With the variable unset it
looks beside the running application, then on PATH. The game never builds
or installs the helper.

## Asset and process lifetime

For a clip inside a larger bundle, pass an `io.SectionReader` starting at
the clip's first byte. Keep the underlying reader open during playback.
GStreamer requests byte ranges over pipes, and Go checks each request
against the declared clip length. The helper receives the container type
and length. The bundle stays in place.

Opening a film indexes its presentation timestamps and closes the indexing
process. Playback starts another process on demand. Frames skipped during
seeking transfer only metadata. Seeking backwards restarts the decoder.
Each frame pull has a 30-second timeout. Close a standalone decoder when
finished, including after cancellation. A `video.Player` takes ownership
of its decoder and closes it when the player closes.
