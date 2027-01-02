// Shared decoder entry points for the Node baker and browser worker.
async function instance(lib) {
    if (!lib.instance) {
        lib.instance = await lib.exports({wasmBinary: lib.wasmBinary, locateFile: name => name, print() {}, printErr() {}});
        if (lib.instance.initializeBasis) lib.instance.initializeBasis();
    }
    return lib.instance;
}

async function decode(library, kind, cfg, data) {
    if (kind === "fbx") return library.exports(library.wasmBinary, data);
    if (kind === "meshopt") {
        const decoder = library.exports;
        await decoder.ready;
        const out = new Uint8Array(cfg.count * cfg.byteStride);
        decoder.decodeGltfBuffer(out, cfg.count, cfg.byteStride, data, cfg.mode, cfg.filter);
        return out;
    }
    const lib = await instance(library);
    if (kind === "avif") {
        const image = lib.decode(data, 8);
        if (!image || image.width !== cfg.Width || image.height !== cfg.Height ||
            image.data.byteLength !== cfg.Width * cfg.Height * 4) throw Error("invalid AVIF image");
        return new Uint8Array(image.data);
    }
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
            const out = new Uint8Array(size + 8);
            const view = new DataView(out.buffer);
            view.setUint32(0, width, true);
            view.setUint32(4, height, true);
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
    const out = new Uint8Array(cfg.Bytes);
    const view = new DataView(out.buffer);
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
            const index = face.GetValue(j);
            if (index < 0 || index >= cfg.Vertices || index >= 2 ** (8 * cfg.IndexSize))
                throw Error("invalid Draco index");
            if (cfg.IndexSize === 4) view.setUint32(pos, index, true);
            else if (cfg.IndexSize === 2) view.setUint16(pos, index, true);
            else view.setUint8(pos, index);
            pos += cfg.IndexSize;
        }
    }
    for (const used of [face, buffer, mesh, decoder]) lib.destroy(used);
    return out;
}
