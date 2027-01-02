#ifndef TROGON_MESHSHADER_NATIVE_H
#define TROGON_MESHSHADER_NATIVE_H
#include <stdint.h>

typedef struct MeshScene MeshScene;
int trogon_mesh_open(MeshScene **out, uint32_t w, uint32_t h,
                     const void *data, uint32_t bytes, uint32_t groups,
                     const void *ms, uint32_t ms_size, const void *fs, uint32_t fs_size);
int trogon_mesh_render(MeshScene *s, const uint32_t *commands, uint32_t count, void *pixels);
void trogon_mesh_close(MeshScene *s);
#endif
