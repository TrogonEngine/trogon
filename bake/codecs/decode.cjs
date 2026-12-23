// Only the embedded decoder and WASM come from the baker. Mesh bytes
// follow them on stdin and are passed to the decoder as a byte array.
const fs = require("node:fs");
const [kind, codeBytes, wasmBytes, options] = process.argv.slice(1);
const input = fs.readFileSync(0);
const offset = Number(codeBytes) + Number(wasmBytes);
if (input.length <= offset) throw Error("truncated input");
const factory = {exports: {}};
require("node:vm").compileFunction(input.toString("utf8", 0, Number(codeBytes)),
    ["module", "exports", "require", "__dirname"])(factory, factory.exports, require, ".");
const wasmBinary = input.subarray(Number(codeBytes), offset);
const data = new Uint8Array(input.buffer, input.byteOffset + offset, input.length - offset);
const cfg = JSON.parse(options);

async function decode() {
    if (kind === "meshopt") {
        const decoder = factory.exports;
        await decoder.ready;
        const out = new Uint8Array(cfg.count * cfg.byteStride);
        decoder.decodeGltfBuffer(out, cfg.count, cfg.byteStride, data, cfg.mode, cfg.filter);
        return out;
    }
    const lib = await factory.exports({wasmBinary, print() {}, printErr() {}});
    if (kind === "basis-file") {
        lib.initializeBasis();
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
        lib.initializeBasis();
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
    return out;
}

decode().then(out => process.stdout.write(out)).catch(err => {
    console.error(err.message);
    process.exitCode = 1;
});
