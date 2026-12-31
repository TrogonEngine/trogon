// Companion for render/meshshader. All control words use the host byte
// order. One process holds the Vulkan device for the lifetime of one scene.
#include "native.h"
#include <stdio.h>
#include <stdlib.h>

static int reply(int32_t code) {
    return fwrite(&code, sizeof(code), 1, stdout) == 1 && fflush(stdout) == 0;
}

int main(void) {
    uint32_t h[7];
    if (fread(h, sizeof(h), 1, stdin) != 1 || h[0] != 0x4d534831) return 1;
    const uint32_t w = h[1], height = h[2], words = h[3], groups = h[4];
    const uint32_t ms = h[5], fs = h[6];
    if (!w || w > 8192 || !height || height > 8192 || !words || words > (1u << 28)
        || !groups || groups > 65535 || !ms || !fs || ((ms | fs) & 3u)
        || ms > (1u << 20) || fs > (1u << 20)) return 1;

    int failed = 1;
    MeshScene *scene = NULL;
    void *data = malloc(words * 4u), *mesh = malloc(ms), *frag = malloc(fs);
    const size_t bytes = (size_t)w * height * 4u;
    void *pixels = NULL;
    uint32_t *commands = NULL;
    size_t cap = 0;
    if (!data || !mesh || !frag || fread(data, 4, words, stdin) != words ||
        fread(mesh, ms, 1, stdin) != 1 || fread(frag, fs, 1, stdin) != 1) goto done;
    int32_t code = trogon_mesh_open(&scene, w, height, data, words * 4u, groups, mesh, ms, frag, fs);
    free(data); data = NULL;
    free(mesh); mesh = NULL;
    free(frag); frag = NULL;
    if (!reply(code) || code) goto done;
    pixels = malloc(bytes);
    if (!pixels) goto done;
    for (;;) {
        uint32_t count;
        size_t n = fread(&count, 1, sizeof(count), stdin);
        if (n == 0 && feof(stdin)) { failed = 0; break; }
        if (n != sizeof(count) || count > (1u << 20)) goto done;
        size_t size = (size_t)count * 33u * sizeof(uint32_t);
        if (size > cap) {
            uint32_t *next = realloc(commands, size);
            if (!next) goto done;
            commands = next;
            cap = size;
        }
        if (size && fread(commands, size, 1, stdin) != 1) goto done;
        code = trogon_mesh_render(scene, commands, count, pixels);
        if (!reply(code) || code) goto done;
        if (fwrite(pixels, bytes, 1, stdout) != 1 || fflush(stdout) != 0) goto done;
    }
done:
    if (scene) trogon_mesh_close(scene);
    free(commands);
    free(pixels);
    free(frag);
    free(mesh);
    free(data);
    return failed;
}
