// Standalone decoder for the trogon_gstreamer build of render/video.
#include <gst/app/gstappsrc.h>
#include <gst/app/gstappsink.h>
#include <gst/video/video.h>
#include <stdio.h>
#include <string.h>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif

typedef struct {
    GstElement *pipeline;
    GstAppSink *sink;
    GstBus *bus;
    guint64 offset, bytes;
} TrogonMovie;

// The demuxer's source thread requests byte ranges while the main thread
// offers frames. Serialize each complete exchange on stdin and stdout.
static GMutex exchange;

static gboolean header(char kind, guint32 width, guint32 height,
                       guint64 timestamp, guint64 duration) {
    guint8 data[25];
    data[0] = kind;
    GST_WRITE_UINT32_LE(data + 1, width);
    GST_WRITE_UINT32_LE(data + 5, height);
    GST_WRITE_UINT64_LE(data + 9, timestamp);
    GST_WRITE_UINT64_LE(data + 17, duration);
    return fwrite(data, 1, sizeof(data), stdout) == sizeof(data) && fflush(stdout) == 0;
}

// Both callbacks are serialized by the source's stream lock. Restrict the
// demuxer to the supplied ReaderAt, including its seeks into the sample table.
static gboolean seek_bytes(GstAppSrc *src, guint64 offset, gpointer user) {
    (void)src;
    TrogonMovie *m = user;
    if (offset > m->bytes) return FALSE;
    m->offset = offset;
    return TRUE;
}

static void need_bytes(GstAppSrc *src, guint amount, gpointer user) {
    TrogonMovie *m = user;
    if (m->offset == m->bytes) {
        gst_app_src_end_of_stream(src);
        return;
    }
    if (!amount || amount == G_MAXUINT) amount = 65536;
    gsize n = MIN(amount, m->bytes - m->offset);
    GstBuffer *b = n <= 64*1024*1024 ? gst_buffer_new_allocate(NULL, n, NULL) : NULL;
    GstMapInfo map;
    gboolean success = FALSE;
    if (b && gst_buffer_map(b, &map, GST_MAP_WRITE)) {
        g_mutex_lock(&exchange);
        success = header('R', n, 0, m->offset, 0) && fread(map.data, 1, n, stdin) == n;
        g_mutex_unlock(&exchange);
        gst_buffer_unmap(b, &map);
    }
    if (!success) {
        if (b) gst_buffer_unref(b);
        GST_ELEMENT_ERROR(src, RESOURCE, READ, ("Cannot read video data"), (NULL));
        gst_app_src_end_of_stream(src);
        return;
    }
    GST_BUFFER_OFFSET(b) = m->offset;
    m->offset += n;
    GST_BUFFER_OFFSET_END(b) = m->offset;
    gst_app_src_push_buffer(src, b);
}

static void tr_movie_close(TrogonMovie *m) {
    if (m->pipeline) {
        // Join the streaming threads before sending the final status.
        gst_element_set_state(m->pipeline, GST_STATE_NULL);
        gst_object_unref(m->pipeline);
    }
    if (m->bus) gst_object_unref(m->bus);
    if (m->sink) gst_object_unref(m->sink);
    g_free(m);
}

static char message[384];

static int movie_error(GError *error, const char *fallback) {
    g_strlcpy(message, error ? error->message : fallback, sizeof(message));
    if (error) g_error_free(error);
    return -1;
}

static TrogonMovie *tr_movie_open(gint64 bytes, gboolean webm) {
    GError *error = NULL;
    if (!gst_init_check(NULL, NULL, &error)) {
        movie_error(error, "Cannot initialize GStreamer");
        return NULL;
    }
    TrogonMovie *m = g_new0(TrogonMovie, 1);
    m->bytes = bytes;
    // Fixed pipeline, with neither paths nor stream metadata in the text.
    gchar *pipeline = g_strdup_printf(
        "appsrc name=input ! %s name=demux demux.video_0 ! decodebin ! "
        "videoconvert ! video/x-raw,format=RGBA,width=[1,8192],height=[1,8192] ! "
        "appsink name=output sync=false max-buffers=2 wait-on-eos=false",
        webm ? "matroskademux" : "qtdemux");
    m->pipeline = gst_parse_launch(pipeline, &error);
    g_free(pipeline);
    if (!m->pipeline || error) goto fail;
    m->bus = gst_element_get_bus(m->pipeline);
    m->sink = GST_APP_SINK(gst_bin_get_by_name(GST_BIN(m->pipeline), "output"));
    GstAppSrc *src = GST_APP_SRC(gst_bin_get_by_name(GST_BIN(m->pipeline), "input"));
    GstAppSrcCallbacks callbacks = { .need_data = need_bytes, .seek_data = seek_bytes };
    gst_app_src_set_size(src, bytes);
    gst_app_src_set_stream_type(src, GST_APP_STREAM_TYPE_RANDOM_ACCESS);
    gst_app_src_set_callbacks(src, &callbacks, m, NULL);
    gst_object_unref(src);
    if (gst_element_set_state(m->pipeline, GST_STATE_PLAYING) == GST_STATE_CHANGE_FAILURE) goto fail;
    return m;
fail:
    movie_error(error, "Cannot start video pipeline");
    tr_movie_close(m);
    return NULL;
}

static gboolean send_pixels(GstVideoInfo *vi, GstBuffer *buf) {
    GstVideoFrame frame;
    if (!gst_video_frame_map(&frame, vi, buf, GST_MAP_READ)) return FALSE;
    const guint8 *source = GST_VIDEO_FRAME_PLANE_DATA(&frame, 0);
    size_t row = (size_t)GST_VIDEO_INFO_WIDTH(vi) * 4;
    gboolean ok = TRUE;
    for (int y = 0; y < GST_VIDEO_INFO_HEIGHT(vi); y++) {
        if (fwrite(source, 1, row, stdout) != row) {
            ok = FALSE;
            break;
        }
        source += GST_VIDEO_FRAME_PLANE_STRIDE(&frame, 0);
    }
    gst_video_frame_unmap(&frame);
    return ok && fflush(stdout) == 0;
}

// 0 polls again, 1 returns a frame, 2 ends the stream, 3 means the exchange
// broke, and -1 reports a GStreamer error.
static int tr_movie_pull(TrogonMovie *m) {
    GstSample *sample = gst_app_sink_try_pull_sample(m->sink, 25*GST_MSECOND);
    if (!sample) {
        GstMessage *msg = gst_bus_pop_filtered(m->bus, GST_MESSAGE_ERROR);
        if (msg) {
            GError *error = NULL;
            gst_message_parse_error(msg, &error, NULL);
            gst_message_unref(msg);
            return movie_error(error, "Video decoder failed");
        }
        return gst_app_sink_is_eos(m->sink) ? 2 : 0;
    }
    GstVideoInfo vi;
    GstBuffer *buf = gst_sample_get_buffer(sample);
    GstCaps *caps = gst_sample_get_caps(sample);
    int result = -1;
    if (!caps || !buf || !gst_video_info_from_caps(&vi, caps) ||
        GST_VIDEO_INFO_FORMAT(&vi) != GST_VIDEO_FORMAT_RGBA || !GST_BUFFER_PTS_IS_VALID(buf)) {
        movie_error(NULL, "Missing video format or timestamp");
        goto done;
    }
    int width = GST_VIDEO_INFO_WIDTH(&vi), height = GST_VIDEO_INFO_HEIGHT(&vi);
    guint64 duration = GST_BUFFER_DURATION_IS_VALID(buf) ? GST_BUFFER_DURATION(buf) : 0;
    g_mutex_lock(&exchange);
    int request = header('F', width, height, GST_BUFFER_PTS(buf), duration) ? getchar() : EOF;
    if (request == 'M') {
        result = 1; // Metadata only, while indexing or skipping a frame.
    } else if (request == 'P') {
        result = send_pixels(&vi, buf) ? 1 : 3;
    } else {
        result = 3;
    }
    g_mutex_unlock(&exchange);
done:
    gst_sample_unref(sample);
    return result;
}

int main(int argc, char **argv) {
    if (argc != 3 || (strcmp(argv[1], "webm") && strcmp(argv[1], "mp4"))) return 2;
    gint64 size;
    if (!g_ascii_string_to_signed(argv[2], 10, 12, G_MAXINT64, &size, NULL)) return 2;
#ifdef _WIN32
    _setmode(_fileno(stdin), _O_BINARY);
    _setmode(_fileno(stdout), _O_BINARY);
#endif
    TrogonMovie *m = tr_movie_open(size, !strcmp(argv[1], "webm"));
    if (m) {
        int result;
        do {
            result = tr_movie_pull(m);
        } while (result == 0 || result == 1);
        if (result == 3) return 1; // Broken exchange, do not write more bytes.
        tr_movie_close(m);
        if (result == 2) return header('E', 0, 0, 0, 0) ? 0 : 1;
    }
    size_t n = strlen(message);
    if (header('X', n, 0, 0, 0)) fwrite(message, 1, n, stdout);
    return 1;
}
