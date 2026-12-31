// Converts one in-memory FBX scene to typed streams. Each import gets a
// fresh Wasm instance. No file or network access is exposed to the module.
#include "ufbx.h"
#include <math.h>
#include <stdlib.h>
#include <string.h>

#define IMPORT(name) __attribute__((import_module("fbx"), import_name(#name))) extern void name
#define STR(s) (s).data, (s).length
#define EACH(i, list) for (size_t i = 0; i < (list).count; i++)
#define LIMIT (64u << 20)

IMPORT(failure)(const char *, size_t);
IMPORT(node)(unsigned id, int parent, const char *, size_t, const double *trs);
IMPORT(camera)(unsigned id, int ortho, double aspect, double yfov, double sx, double sy, double near, double far);
IMPORT(light)(unsigned id, int type, double r, double g, double b, double intensity, double inner, double outer);
IMPORT(material)(unsigned id, const char *, size_t, const float *);
IMPORT(texture)(unsigned role, unsigned id, const char *, size_t, const void *, size_t, int, int);
IMPORT(mesh)(unsigned id, const char *, size_t);
IMPORT(part)(unsigned slot, unsigned mode);
IMPORT(attribute)(unsigned kind, const void *, unsigned count);
IMPORT(joints)(const unsigned *, const float *, unsigned count, int rigid);
IMPORT(shape)(const char *, size_t, float weight);
IMPORT(bindMesh)(unsigned node_id, unsigned mesh_id, const int *, unsigned count);
IMPORT(clip)(const char *, size_t);
IMPORT(track)(unsigned target, unsigned path, const float *, const float *, unsigned count, unsigned width);

static void fail(const char *s) {
    failure(s, strlen(s));
    __builtin_trap();
}

static void *array(size_t n, size_t size) {
    if (n > LIMIT / size) fail("FBX array exceeds 64 MiB");
    void *p = calloc(n, size);
    if (!p && n) fail("FBX decoder memory limit");
    return p;
}

static void put3(float *p, ufbx_vec3 v) {
    p[0] = v.x; p[1] = v.y; p[2] = v.z;
}

static void put4(float *p, ufbx_vec4 v) {
    p[0] = v.x; p[1] = v.y; p[2] = v.z; p[3] = v.w;
}

static void emit_node(ufbx_node *n) {
    ufbx_transform t = n->local_transform;
    double trs[] = {t.translation.x, t.translation.y, t.translation.z,
        t.rotation.x, t.rotation.y, t.rotation.z, t.rotation.w, t.scale.x, t.scale.y, t.scale.z};
    node(n->typed_id, n->parent ? (int)n->parent->typed_id : -1, STR(n->name), trs);
    if (n->camera) {
        ufbx_camera *c = n->camera;
        camera(n->typed_id, c->projection_mode == UFBX_PROJECTION_MODE_ORTHOGRAPHIC,
            c->aspect_ratio, c->field_of_view_deg.y, c->orthographic_size.x,
            c->orthographic_size.y, c->near_plane, c->far_plane);
    }
    if (n->light && n->light->cast_light && n->light->type <= UFBX_LIGHT_SPOT) {
        ufbx_light *l = n->light;
        light(n->typed_id, l->type, l->color.x, l->color.y, l->color.z, l->intensity, l->inner_angle, l->outer_angle);
    }
}

static ufbx_texture *file_texture(ufbx_material_map *m) {
    ufbx_texture *t = m->texture_enabled ? m->texture : NULL;
    if (t && t->file_textures.count) t = t->file_textures.data[0];
    return t && t->type == UFBX_TEXTURE_FILE ? t : NULL;
}

static void emit_material(ufbx_material *m) {
    ufbx_material_pbr_maps *p = &m->pbr;
    ufbx_texture *maps[] = {file_texture(&p->base_color), file_texture(&p->normal_map),
                            file_texture(&p->emission_color)};
    ufbx_vec3 c = p->base_color.value_vec3;
    ufbx_vec3 e = p->emission_color.value_vec3;
    double b = p->base_factor.has_value ? p->base_factor.value_real : 1;
    double f = p->emission_factor.has_value ? p->emission_factor.value_real : 1;
    if (!p->base_color.has_value) c = (ufbx_vec3){{1,1,1}};
    if (maps[2] && !p->emission_color.has_value) e = (ufbx_vec3){{1,1,1}};
    float values[] = {c.x*b, c.y*b, c.z*b, p->opacity.has_value ? p->opacity.value_real : 1,
        p->metalness.value_real, p->roughness.has_value ? p->roughness.value_real : 0.55,
        e.x*f, e.y*f, e.z*f};
    material(m->typed_id, STR(m->name), values);
    for (unsigned i = 0; i < 3; i++) {
        ufbx_texture *t = maps[i];
        if (!t) continue;
        ufbx_string name = t->relative_filename.length ? t->relative_filename : t->filename;
        texture(i, t->typed_id, STR(name), t->content.data, t->content.size,
                t->wrap_u == UFBX_WRAP_CLAMP, t->wrap_v == UFBX_WRAP_CLAMP);
    }
}

// The indices returned by ufbx refer to face corners. Preserve hard edges,
// UV seams and per-corner color, remapping only the corners used by a part.
enum { INDEX, POSITION, NORMAL, UV0, UV1, COLOR, JOINTS, WEIGHTS, DELTA, DELTA_NORMAL };

typedef struct {
    ufbx_blend_channel *channels[16];
    unsigned count, targets;
} Morphs;

static Morphs morphs(ufbx_mesh *m) {
    Morphs result = {0};
    EACH(i, m->blend_deformers) {
        ufbx_blend_deformer *d = m->blend_deformers.data[i];
        EACH(j, d->channels) {
            ufbx_blend_channel *c = d->channels.data[j];
            if (!c->keyframes.count) continue;
            if (c->keyframes.count > 16 - result.targets) fail("FBX mesh exceeds 16 morph targets");
            result.channels[result.count++] = c;
            result.targets += c->keyframes.count;
        }
    }
    return result;
}

static void emit_skin(ufbx_skin_deformer *skin, bool rigid) {
    unsigned count = skin->clusters.count;
    if (count > 128 - rigid) fail("FBX skin exceeds 128 joints");
    unsigned ids[128];
    float matrices[128][16] = {0};
    EACH(i, skin->clusters) {
        ufbx_skin_cluster *c = skin->clusters.data[i];
        if (!c->bone_node) fail("missing FBX bone");
        ids[i] = c->bone_node->typed_id;
        for (int j = 0; j < 4; j++) put3(matrices[i] + 4*j, c->geometry_to_bone.cols[j]);
        matrices[i][15] = 1;
    }
    if (rigid) {
        // Vertices with no weights follow the mesh node.
        for (int k = 0; k < 4; k++) matrices[count][k*5] = 1;
    }
    joints(ids, &matrices[0][0], count, rigid);
}

static bool emit_vertices(ufbx_mesh *m, ufbx_skin_deformer *skin, Morphs *morph,
                          unsigned *corners, unsigned n) {
    float *v = array(n, 4*sizeof(float));
    bool rigid = false;
    for (unsigned i = 0; i < n; i++)
        put3(v + i*3, ufbx_get_vertex_vec3(&m->vertex_position, corners[i]));
    attribute(POSITION, v, n);
    if (m->vertex_normal.exists) {
        for (unsigned i = 0; i < n; i++)
            put3(v + i*3, ufbx_get_vertex_vec3(&m->vertex_normal, corners[i]));
        attribute(NORMAL, v, n);
    }
    for (unsigned k = 0; k < m->uv_sets.count && k < 2; k++) {
        ufbx_vertex_vec2 *uv = &m->uv_sets.data[k].vertex_uv;
        if (!uv->exists) continue;
        for (unsigned i = 0; i < n; i++) {
            ufbx_vec2 st = ufbx_get_vertex_vec2(uv, corners[i]);
            v[i*2] = st.x;
            v[i*2+1] = 1 - st.y;
        }
        attribute(UV0 + k, v, n);
    }
    if (m->vertex_color.exists) {
        for (unsigned i = 0; i < n; i++)
            put4(v + i*4, ufbx_get_vertex_vec4(&m->vertex_color, corners[i]));
        attribute(COLOR, v, n);
    }
    if (skin) {
        uint16_t *ids = array(n, 4*sizeof(uint16_t));
        memset(v, 0, n*4*sizeof(float));
        for (unsigned i = 0; i < n; i++) {
            unsigned index = m->vertex_indices.data[corners[i]];
            if (index >= skin->vertices.count) fail("invalid FBX skin vertex");
            ufbx_skin_vertex vert = skin->vertices.data[index];
            double sum = 0;
            for (unsigned j = 0; j < vert.num_weights && j < 4; j++) {
                ufbx_skin_weight w = skin->weights.data[vert.weight_begin+j];
                ids[i*4+j] = w.cluster_index;
                v[i*4+j] = w.weight;
                sum += w.weight;
            }
            if (sum > 0) {
                for (unsigned j = 0; j < 4; j++) v[i*4+j] /= sum;
            } else {
                ids[i*4] = skin->clusters.count;
                v[i*4] = 1;
                rigid = true;
            }
        }
        attribute(JOINTS, ids, n);
        attribute(WEIGHTS, v, n);
        free(ids);
    }
    for (unsigned k = 0; k < morph->count; k++) {
        ufbx_blend_channel *c = morph->channels[k];
        EACH(j, c->keyframes) {
            ufbx_blend_shape *s = c->keyframes.data[j].shape;
            if (!s) fail("missing FBX blend shape");
            for (int normal = 0; normal <= (s->normal_offsets.count > 0); normal++) {
                ufbx_vec3_list offsets = normal ? s->normal_offsets : s->position_offsets;
                memset(v, 0, n*3*sizeof(float));
                for (unsigned i = 0; i < n; i++) {
                    unsigned vertex = m->vertex_indices.data[corners[i]];
                    unsigned ix = ufbx_get_blend_shape_offset_index(s, vertex);
                    if (ix < offsets.count) put3(v + i*3, offsets.data[ix]);
                }
                attribute(normal ? DELTA_NORMAL : DELTA, v, n);
            }
        }
    }
    free(v);
    return rigid;
}

static void emit_mesh(ufbx_mesh *m) {
    if (!m->instances.count || !m->num_indices) return;
    if (m->num_indices > 6000000 || m->num_triangles > 2000000) fail("FBX geometry budget exceeded");
    if (m->skin_deformers.count > 1) fail("multiple FBX skin deformers on one mesh");
    ufbx_skin_deformer *skin = m->skin_deformers.count ? m->skin_deformers.data[0] : NULL;
    if (skin && skin->clusters.count > 128) fail("FBX skin exceeds 128 joints");
    if (skin && !skin->clusters.count) skin = NULL;
    mesh(m->typed_id, STR(m->name));
    Morphs morph = morphs(m);
    for (unsigned i = 0; i < morph.count; i++) {
        ufbx_blend_channel *c = morph.channels[i];
        EACH(j, c->keyframes) shape(STR(c->name), c->keyframes.data[j].effective_weight);
    }
    unsigned *map = array(m->num_indices, sizeof(unsigned));
    bool rigid = false;
    EACH(k, m->material_parts) {
        ufbx_mesh_part *p = &m->material_parts.data[k];
        unsigned sizes[] = {p->num_point_faces, 2*p->num_line_faces, 3*p->num_triangles};
        for (unsigned kind = 0; kind < 3; kind++) {
            unsigned size = sizes[kind];
            if (!size) continue;
            unsigned *indices = array(size, sizeof(unsigned));
            unsigned *corners = array(size, sizeof(unsigned));
            unsigned n = 0, count = 0;
            EACH(j, p->face_indices) {
                ufbx_face f = m->faces.data[p->face_indices.data[j]];
                if (f.num_indices >= 3 && kind == 2) {
                    count += 3*ufbx_triangulate_face(indices + count, size-count, m, f);
                } else if (kind < 2 && f.num_indices == kind + 1) {
                    if (size-count < f.num_indices) fail("invalid FBX part size");
                    for (unsigned l = 0; l < f.num_indices; l++) indices[count++] = f.index_begin+l;
                }
            }
            if (count != size) fail("could not triangulate FBX polygon");
            for (unsigned j = 0; j < count; j++) {
                unsigned corner = indices[j];
                if (corner >= m->num_indices) fail("invalid FBX corner");
                if (!map[corner]) {
                    corners[n] = corner;
                    map[corner] = ++n;
                }
                indices[j] = map[corner] - 1;
            }
            part(p->index, kind == 2 ? 4 : kind);
            attribute(INDEX, indices, count);
            rigid |= emit_vertices(m, skin, &morph, corners, n);
            for (unsigned j = 0; j < n; j++) map[corners[j]] = 0;
            free(corners);
            free(indices);
        }
    }
    free(map);
    if (skin) emit_skin(skin, rigid);
    EACH(i, m->instances) {
        ufbx_node *n = m->instances.data[i];
        int *materials = array(n->materials.count, sizeof(int));
        EACH(j, n->materials) materials[j] = n->materials.data[j] ? (int)n->materials.data[j]->typed_id : -1;
        bindMesh(n->typed_id, m->typed_id, materials, n->materials.count);
        free(materials);
    }
}

static void emit_keys(ufbx_baked_node *node, unsigned path) {
    ufbx_baked_vec3_list v = path == 0 ? node->translation_keys : node->scale_keys;
    ufbx_baked_quat_list q = node->rotation_keys;
    unsigned n = path == 1 ? q.count : v.count, width = path == 1 ? 4 : 3;
    if (!n) return;
    float *times = array(n, sizeof(float)), *values = array(n, width*sizeof(float));
    for (unsigned i = 0; i < n; i++) {
        if (path == 1) {
            times[i] = q.data[i].time;
            ufbx_quat r = q.data[i].value;
            put4(values + i*4, (ufbx_vec4){{r.x, r.y, r.z, r.w}});
        } else {
            times[i] = v.data[i].time;
            put3(values + i*3, v.data[i].value);
        }
    }
    track(node->typed_id, path, times, values, n, width);
    free(times);
    free(values);
}

// Progressive shapes are a piecewise linear curve through the neutral
// pose and the channel's target weights. Emit a glTF weight per shape.
static void sample_channel(ufbx_blend_channel *c, double w, float *out) {
    int prev = -1, next = -1, n = (int)c->keyframes.count;
    ufbx_blend_keyframe *keys = c->keyframes.data;
    int step = w < 0 ? -1 : 1;
    for (int i = step > 0 ? 0 : n-1; i >= 0 && i < n; i += step) {
        if (keys[i].target_weight * step <= 0) continue;
        prev = next;
        next = i;
        if ((keys[i].target_weight - w)*step >= 0) break;
    }
    if (next < 0) {
        // A single positive target can be animated below zero.
        if (n == 1 && keys[0].target_weight != 0) out[0] = w / keys[0].target_weight;
        return;
    }
    double a = prev < 0 ? 0 : keys[prev].target_weight;
    double b = keys[next].target_weight;
    double t = a == b ? 1 : (w-a)/(b-a);
    if (prev >= 0) out[prev] = 1-t;
    out[next] = t;
}

static int compare_time(const void *a, const void *b) {
    double x = *(const double *)a, y = *(const double *)b;
    return (x > y) - (x < y);
}

static void emit_weights(ufbx_mesh *m, ufbx_baked_anim *bake, ufbx_anim_stack *stack, double rate) {
    if (!m->instances.count || !m->blend_deformers.count || !m->num_indices) return;
    Morphs morph = morphs(m);
    // Keep each authored time, including off-grid keys. Weights for every
    // shape share one sampler in glTF, so merge the channels' key times.
    ufbx_baked_vec3_list keys[16] = {0};
    unsigned num_keys = 0;
    for (unsigned k = 0; k < morph.count; k++) {
        ufbx_baked_element *e = ufbx_find_baked_element(bake, &morph.channels[k]->element);
        if (!e) continue;
        EACH(j, e->props) {
            ufbx_baked_prop *p = &e->props.data[j];
            if (strcmp(p->name.data, "DeformPercent") != 0) continue;
            keys[k] = p->keys;
            if (keys[k].count > 4000000-num_keys) fail("excessive FBX shape keys");
            num_keys += keys[k].count;
            break;
        }
    }
    if (!num_keys) return;
    double duration = stack->time_end - stack->time_begin;
    if (duration == 0) duration = bake->key_time_max;
    if (!(duration >= 0 && duration <= 65535)) fail("invalid FBX animation duration");
    unsigned steps = (unsigned)ceil(rate*duration);
    if (steps+1+num_keys > 4000000) fail("excessive FBX morph keyframes");
    double *ticks = array(steps+1+num_keys, sizeof(double));
    unsigned used = 0;
    for (unsigned i = 0; i <= steps; i++) ticks[used++] = steps ? duration*i/steps : 0;
    for (unsigned k = 0; k < morph.count; k++) {
        EACH(i, keys[k]) {
            double t = keys[k].data[i].time;
            if (t >= 0 && t <= duration) ticks[used++] = t;
        }
    }
    qsort(ticks, used, sizeof(double), compare_time);
    unsigned count = 0;
    for (unsigned i = 0; i < used; i++) {
        if (!count || (float)ticks[i] > (float)ticks[count-1]) ticks[count++] = ticks[i];
    }
    if (count > 4000000 / morph.targets) fail("excessive FBX morph keyframes");
    float *times = array(count, sizeof(float));
    float *values = array(count, morph.targets*sizeof(float));
    for (unsigned i = 0; i < count; i++) {
        double t = ticks[i];
        times[i] = t;
        float *dst = values + i*morph.targets;
        for (unsigned k = 0; k < morph.count; k++) {
            ufbx_blend_channel *c = morph.channels[k];
            sample_channel(c, ufbx_evaluate_blend_weight(stack->anim, c, stack->time_begin + t), dst);
            dst += c->keyframes.count;
        }
    }
    free(ticks);
    EACH(i, m->instances) track(m->instances.data[i]->typed_id, 3, times, values, count, morph.targets);
    free(times);
    free(values);
}

static void emit_animation(ufbx_scene *s, ufbx_anim_stack *stack) {
    ufbx_bake_opts opts = {0};
    opts.temp_allocator.memory_limit = LIMIT;
    opts.result_allocator.memory_limit = LIMIT;
    opts.trim_start_time = true;
    opts.resample_rate = fmin(120, fmax(30, s->settings.frames_per_second));
    ufbx_error error;
    ufbx_baked_anim *b = ufbx_bake_anim(s, stack->anim, &opts, &error);
    if (!b) fail(error.description.data);
    clip(STR(stack->name));
    EACH(i, b->nodes) {
        for (unsigned k = 0; k < 3; k++) emit_keys(&b->nodes.data[i], k);
    }
    EACH(i, s->meshes) emit_weights(s->meshes.data[i], b, stack, opts.resample_rate);
    ufbx_free_baked_anim(b);
}

void load(const void *data, size_t size) {
    ufbx_load_opts opts = {0};
    opts.temp_allocator.memory_limit = 2*LIMIT;
    opts.result_allocator.memory_limit = 3*LIMIT;
    opts.node_depth_limit = 128;
    opts.file_format = UFBX_FILE_FORMAT_FBX;
    opts.generate_missing_normals = true;
    opts.clean_skin_weights = true;
    opts.use_blender_pbr_material = true;
    opts.normalize_normals = true;
    opts.target_axes = opts.target_camera_axes = opts.target_light_axes = ufbx_axes_right_handed_y_up;
    opts.target_unit_meters = 1;
    opts.space_conversion = UFBX_SPACE_CONVERSION_MODIFY_GEOMETRY;
    opts.geometry_transform_handling = UFBX_GEOMETRY_TRANSFORM_HANDLING_HELPER_NODES;
    opts.inherit_mode_handling = UFBX_INHERIT_MODE_HANDLING_COMPENSATE;
    ufbx_error error;
    ufbx_scene *s = ufbx_load_memory(data, size, &opts, &error);
    if (!s) fail(error.description.data);
    if (s->nodes.count > 100000 || s->materials.count > 16384 || s->anim_stacks.count > 1024)
        fail("FBX scene exceeds import limits");
    EACH(i, s->nodes) emit_node(s->nodes.data[i]);
    EACH(i, s->materials) emit_material(s->materials.data[i]);
    EACH(i, s->meshes) emit_mesh(s->meshes.data[i]);
    EACH(i, s->anim_stacks) emit_animation(s, s->anim_stacks.data[i]);
    ufbx_free_scene(s);
}
