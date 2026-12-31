// ufbx provides face-corner attributes, triangulation, bind matrices and
// baked animation keys. Build one in-memory GLB for the existing glTF
// reader. Only relative image URIs can leave this isolated decoder.
module.exports = async function convert(wasmBinary, data) {
    const limit = 64 << 20;
    const doc = {
        asset: {version: "2.0"}, scene: 0, scenes: [{name: "FBX", nodes: []}],
        nodes: [], meshes: [], materials: [], skins: [], animations: [], cameras: [],
        images: [], textures: [], samplers: [], bufferViews: [], accessors: []
    };
    const parts = [], parents = [], textures = new Map();
    let memory, total = 0, names = 0, count = 0, samples = 0;
    let material, mesh, primitive, clip;
    const utf8 = new TextDecoder();
    const bytes = (ptr, size) => new Uint8Array(memory.buffer, ptr, size);
    const floats = (ptr, size) => new Float32Array(memory.buffer, ptr, size);
    const str = (ptr, size) => {
        if ((names += size) > 8 << 20 || size > 65536) throw Error("FBX name budget exceeded");
        return utf8.decode(bytes(ptr, size));
    };
    const finite = x => {
        if (!Number.isFinite(x)) throw Error("non-finite FBX value");
        return x;
    };
    const unit = x => Math.max(0, Math.min(1, finite(x)));
    const align = n => (n + 3) & ~3;
    function view(raw) {
        const byteLength = raw.byteLength, byteOffset = total;
        if (!byteLength || byteLength > limit-total || doc.bufferViews.length >= 65536)
            throw Error("FBX buffer budget exceeded");
        total += align(byteLength);
        // Copy now. Growth of Wasm memory detaches previous ArrayBuffers.
        parts.push(new Uint8Array(raw.buffer, raw.byteOffset, byteLength).slice());
        return doc.bufferViews.push({buffer: 0, byteLength, byteOffset}) - 1;
    }
    function accessor(raw, count, type, componentType = 5126) {
        const bufferView = view(raw);
        return doc.accessors.push({bufferView, componentType, count, type}) - 1;
    }
    const semantic = ["", "POSITION", "NORMAL", "TEXCOORD_0", "TEXCOORD_1",
        "COLOR_0", "JOINTS_0", "WEIGHTS_0", "POSITION", "NORMAL"];
    const width = [1, 3, 3, 2, 2, 4, 4, 4, 3, 3];
    const paths = ["translation", "rotation", "scale", "weights"];
    const fbx = {
        failure(ptr, size) { throw Error(str(ptr, size)); },
        node(id, parent, ptr, size, transform) {
            const a = Array.from(new Float64Array(memory.buffer, transform, 10), finite);
            parents[id] = parent;
            doc.nodes[id] = {
                name: str(ptr, size), translation: a.slice(0, 3),
                rotation: a.slice(3, 7), scale: a.slice(7)
            };
        },
        camera(id, ortho, aspectRatio, fov, x, y, near, far) {
            const znear = near > 0 ? near : 0.01, zfar = far > znear ? far : znear + 1000;
            const yfov = fov > 0 && fov < 180 ? fov*Math.PI/180 : Math.PI/4;
            const lens = ortho ?
                {type: "orthographic", orthographic: {xmag: x/2, ymag: y/2, znear, zfar}} :
                {type: "perspective", perspective: {aspectRatio: aspectRatio || 1, yfov, znear, zfar}};
            doc.nodes[id].camera = doc.cameras.push({...lens, name: doc.nodes[id].name}) - 1;
        },
        light(id, kind, r, g, b, intensity, inner, outer) {
            const ext = "KHR_lights_punctual";
            doc.extensionsUsed = [ext];
            doc.extensions ??= {[ext]: {lights: []}};
            const light = {type: ["point", "directional", "spot"][kind],
                color: [r,g,b].map(unit), intensity: Math.max(0, intensity), name: doc.nodes[id].name};
            if (kind === 2) {
                const outerConeAngle = Math.min(Math.PI/2, outer > 0 ? outer*Math.PI/360 : Math.PI/4);
                const innerConeAngle = Math.max(0, Math.min(inner*Math.PI/360, outerConeAngle-1e-5));
                light.spot = {innerConeAngle, outerConeAngle};
            }
            const index = doc.extensions[ext].lights.push(light) - 1;
            doc.nodes[id].extensions = {[ext]: {light: index}};
        },
        material(id, ptr, size, values) {
            const a = Array.from(floats(values, 9), unit);
            material = doc.materials[id] = {
                name: str(ptr, size), pbrMetallicRoughness: {
                    baseColorFactor: a.slice(0, 4), metallicFactor: a[4], roughnessFactor: a[5]
                }, emissiveFactor: a.slice(6)
            };
            if (a[3] < 1) material.alphaMode = "BLEND";
        },
        texture(role, id, ptr, size, image, length, clampU, clampV) {
            if (!textures.has(id)) {
                const file = str(ptr, size).replaceAll("\\", "/").replace(/^(\.\/)+/, "");
                if (!length && !file) return;
                const img = length ? {bufferView: view(bytes(image, length))} :
                    {uri: file.split("/").map(encodeURIComponent).join("/")};
                const source = doc.images.push(img) - 1;
                const sampler = doc.samplers.push({
                    wrapS: clampU ? 33071 : 10497, wrapT: clampV ? 33071 : 10497
                }) - 1;
                textures.set(id, doc.textures.push({source, sampler}) - 1);
            }
            const info = {index: textures.get(id)};
            if (role === 0) material.pbrMetallicRoughness.baseColorTexture = info;
            if (role === 1) material.normalTexture = info;
            if (role === 2) material.emissiveTexture = info;
        },
        mesh(id, ptr, size) {
            mesh = {id, name: str(ptr, size), primitives: [], slots: [], weights: [],
                targetNames: [], bindings: new Map()};
        },
        shape(ptr, size, weight) {
            mesh.targetNames.push(str(ptr, size));
            mesh.weights.push(finite(weight));
        },
        part(slot, mode) {
            primitive = {mode, attributes: {}};
            mesh.primitives.push(primitive);
            mesh.slots.push(slot);
        },
        attribute(kind, ptr, n) {
            const k = width[kind];
            const component = kind === 0 ? 5125 : kind === 6 ? 5123 : 5126;
            const raw = bytes(ptr, n * k * (kind === 6 ? 2 : 4));
            const a = accessor(raw, n, k === 1 ? "SCALAR" : "VEC"+k, component);
            if (!kind) primitive.indices = a;
            else if (kind < 8) primitive.attributes[semantic[kind]] = a;
            else {
                primitive.targets ??= [];
                if (kind === 8) primitive.targets.push({});
                primitive.targets.at(-1)[semantic[kind]] = a;
            }
        },
        joints(ptr, matrices, n, rigid) {
            const length = n + rigid;
            mesh.skin = {joints: Array.from(new Uint32Array(memory.buffer, ptr, n)),
                inverseBindMatrices: accessor(floats(matrices, length*16), length, "MAT4")};
            mesh.rigid = rigid;
        },
        bindMesh(id, meshID, ptr, length) {
            if (meshID !== mesh.id || !mesh.primitives.length) return;
            if ((count += mesh.primitives.length) > 100000 || length > 16384)
                throw Error("too many FBX mesh parts");
            const ids = new Int32Array(memory.buffer, ptr, length);
            const slots = mesh.slots.map(i => ids[i] >= 0 ? ids[i] : undefined);
            const key = slots.join(",");
            if (!mesh.bindings.has(key)) {
                const primitives = mesh.primitives.map((p, i) => ({...p, material: slots[i]}));
                const value = {name: mesh.name, primitives};
                if (mesh.weights.length) {
                    value.weights = mesh.weights;
                    value.extras = {targetNames: mesh.targetNames};
                }
                mesh.bindings.set(key, doc.meshes.push(value) - 1);
            }
            const node = doc.nodes[id];
            node.mesh = mesh.bindings.get(key);
            if (mesh.skin) {
                const skin = {...mesh.skin};
                if (mesh.rigid) skin.joints = [...skin.joints, id];
                node.skin = doc.skins.push(skin) - 1;
            }
        },
        clip(ptr, size) {
            clip = {name: str(ptr, size), samplers: [], channels: []};
        },
        track(node, kind, timesPtr, valuesPtr, n, k) {
            if (kind === 3 && doc.nodes[node].mesh == null) return;
            if ((samples += n*k) > 4000000) throw Error("too many FBX keyframes");
            const times = floats(timesPtr, n), values = floats(valuesPtr, n*k);
            // FBX ticks can collapse onto one float time. Keep the last
            // sample at each time, including pre-roll trimmed to zero.
            let used = 0;
            for (let i = 0; i < n; i++) {
                const t = Math.max(0, finite(times[i]));
                if (used && t === times[used-1]) used--;
                times[used] = t;
                if (i !== used) values.copyWithin(used*k, i*k, (i+1)*k);
                used++;
            }
            const input = accessor(times.subarray(0, used), used, "SCALAR");
            const output = accessor(values.subarray(0, used*k), kind === 3 ? used*k : used,
                kind === 3 ? "SCALAR" : "VEC"+k);
            const sampler = clip.samplers.push({input, output}) - 1;
            if (!sampler) doc.animations.push(clip);
            clip.channels.push({sampler, target: {node, path: paths[kind]}});
        }
    };
    const {instance} = await WebAssembly.instantiate(wasmBinary, {fbx});
    memory = instance.exports.memory;
    instance.exports._initialize();
    const ptr = instance.exports.malloc(data.length);
    if (!ptr) throw Error("could not allocate FBX input");
    bytes(ptr, data.length).set(data);
    instance.exports.load(ptr, data.length);
    if (!doc.meshes.length) throw Error("FBX contains no drawable mesh");
    for (const [id, parent] of parents.entries()) {
        if (parent < 0) doc.scenes[0].nodes.push(id);
        else (doc.nodes[parent].children ??= []).push(id);
    }
    doc.buffers = [{byteLength: total}];
    const json = new TextEncoder().encode(JSON.stringify(doc));
    const header = align(json.length), size = 28 + header + total;
    if (header > 8 << 20 || size > limit) throw Error("expanded FBX exceeds model budget");
    const out = new Uint8Array(size), words = new DataView(out.buffer);
    const u32 = (i, value) => words.setUint32(i, value, true);
    u32(0, 0x46546c67); u32(4, 2); u32(8, size);
    u32(12, header); u32(16, 0x4e4f534a);
    out.set(json, 20);
    out.fill(32, 20 + json.length, 20 + header);
    u32(20 + header, total); u32(24 + header, 0x004e4942);
    for (let i = 0; i < parts.length; i++) out.set(parts[i], 28 + header + doc.bufferViews[i].byteOffset);
    return out;
};
