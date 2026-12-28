// One process serves all requests of one import. A request on stdin is a
// length, a JSON header of that length, the decoder and its WASM if this
// process does not have them yet, and the compressed bytes. The answer on
// stdout is a status (0 or 1), a length, and the result or the message.
// Only the decoders come from the baker; the rest is passed to them as bytes.
const libs = {};
const input = process.stdin[Symbol.asyncIterator]();
let rest = Buffer.alloc(0);

async function take(size) {
    const out = Buffer.alloc(size);
    for (let at = 0; at < size;) {
        if (!rest.length) {
            const next = await input.next();
            if (next.done) process.exit(0);
            rest = next.value;
        }
        const n = rest.copy(out, at);
        at += n;
        rest = rest.subarray(n);
    }
    return out;
}

function compile(code, wasmBinary) {
    const factory = {exports: {}};
    require("node:vm").compileFunction(code.toString("utf8"),
        ["module", "exports", "require", "__dirname"])(factory, factory.exports, require, ".");
    return {exports: factory.exports, wasmBinary};
}

async function instance(lib) {
    if (!lib.instance) {
        lib.instance = await lib.exports({wasmBinary: lib.wasmBinary, print() {}, printErr() {}});
        if (lib.instance.initializeBasis) lib.instance.initializeBasis();
    }
    return lib.instance;
}

async function decode(library, kind, cfg, data) {
    if (kind === "meshopt") {
        const decoder = library.exports;
        await decoder.ready;
        const out = new Uint8Array(cfg.count * cfg.byteStride);
        decoder.decodeGltfBuffer(out, cfg.count, cfg.byteStride, data, cfg.mode, cfg.filter);
        return out;
    }
    const lib = await instance(library);
    if (kind === "basis-file") {
        const file = new lib.BasisFile(data);
        try {
            if (file.getNumImages() !== 1 || file.getNumLevels(0) < 1) throw Error("expected one Basis image");
            const width = file.getImageWidth(0, 0), height = file.getImageHeight(0, 0);
            const size = width * height * 4;
            if (!width || !height || width > cfg.MaxSide || height > cfg.MaxSide ||
                size > cfg.MaxBytes) throw Error("Basis size limit");
            const rgba32 = 13;
            if (!file.startTranscoding() || file.getImageTranscodedSizeInBytes(0, 0, rgba32) !== size)
                throw Error("invalid Basis image");
            const out = Buffer.alloc(size + 8);
            out.writeUInt32LE(width);
            out.writeUInt32LE(height, 4);
            if (!file.transcodeImage(out.subarray(8), 0, 0, rgba32, 0, 0))
                throw Error("RGBA transcode failed");
            return out;
        } finally {
            file.close();
            file.delete();
        }
    }
    if (kind === "basis") {
        const file = new lib.KTX2File(data);
        try {
            if (!file.isValid() || file.getWidth() !== cfg.Width || file.getHeight() !== cfg.Height ||
                !file.startTranscoding()) throw Error("invalid KTX2 texture");
            const out = new Uint8Array(cfg.Width * cfg.Height * 4);
            const rgba32 = 13;
            if (file.getImageTranscodedSizeInBytes(0, 0, 0, rgba32) !== out.length ||
                !file.transcodeImage(out, 0, 0, 0, rgba32, 0, -1, -1)) throw Error("RGBA transcode failed");
            return out;
        } finally {
            file.close();
            file.delete();
        }
    }

    const decoder = new lib.Decoder(), mesh = new lib.Mesh(), buffer = new lib.DecoderBuffer();
    buffer.Init(data, data.length);
    const result = decoder.DecodeBufferToMesh(buffer, mesh);
    if (!result.ok() || mesh.num_points() !== cfg.Vertices ||
        mesh.num_faces() * 3 !== cfg.Indices) throw Error("Draco geometry count mismatch");
    const out = Buffer.alloc(cfg.Bytes);
    let pos = 0;
    const types = {5126: lib.DT_FLOAT32, 5120: lib.DT_INT8, 5121: lib.DT_UINT8,
                   5122: lib.DT_INT16, 5123: lib.DT_UINT16, 5125: lib.DT_UINT32};
    for (const a of cfg.Attributes) {
        const attribute = decoder.GetAttributeByUniqueId(mesh, a.ID);
        if (!attribute.ptr || attribute.num_components() !== a.Components) throw Error("Draco attribute mismatch");
        const ptr = lib._malloc(a.Bytes);
        if (!ptr || !decoder.GetAttributeDataArrayForAllPoints(mesh, attribute, types[a.Type], a.Bytes, ptr))
            throw Error("Draco attribute decode failed");
        out.set(lib.HEAPU8.subarray(ptr, ptr + a.Bytes), pos);
        pos += a.Bytes;
        lib._free(ptr);
    }
    const face = new lib.DracoInt32Array();
    for (let i = 0; i < mesh.num_faces(); ++i) {
        if (!decoder.GetFaceFromMesh(mesh, i, face)) throw Error("invalid triangle");
        for (let j = 0; j < 3; ++j) {
            out.writeUIntLE(face.GetValue(j), pos, cfg.IndexSize);
            pos += cfg.IndexSize;
        }
    }
    for (const used of [face, buffer, mesh, decoder]) lib.destroy(used);
    return out;
}

async function send(data) {
    await new Promise((done, fail) => process.stdout.write(data, err => err ? fail(err) : done()));
}

async function serve() {
    for (;;) {
        const req = JSON.parse(String(await take((await take(4)).readUInt32LE())));
        const code = await take(req.code), wasm = await take(req.wasm), data = await take(req.data);
        let status = 0, out;
        try {
            if (req.code) libs[req.lib] = compile(code, wasm);
            out = await decode(libs[req.lib], req.kind, req.options, data);
        } catch (err) {
            // A decoder that failed can be left in any state. Start it afresh.
            if (libs[req.lib]) libs[req.lib].instance = null;
            status = 1;
            out = Buffer.from(String(err?.message ?? err));
        }
        const head = Buffer.alloc(8);
        head.writeUInt32LE(status);
        head.writeUInt32LE(out.length, 4);
        await send(head);
        await send(out);
    }
}

serve().catch(err => {
    console.error(err.message);
    process.exit(1);
});
