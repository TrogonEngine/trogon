# Offline decoders

Go embeds the decoder files below. The asset baker
and native scene viewer run them with Node.js. Neither needs npm packages
or a network connection. The browser viewer runs them in Web Workers.
Both paths share [decoder.js](decoder.js). [decode.cjs](decode.cjs)
handles the Node process protocol.

| Source package | Files | License |
| --- | --- | --- |
| draco3d 1.5.7, Google Draco team | draco_decoder_nodejs.js and draco_decoder.wasm | Apache 2.0 |
| three 0.180.0, examples/jsm/libs/basis, Binomial LLC | basis_transcoder.js and basis_transcoder.wasm | Apache 2.0 |
| @jsquash/avif 2.1.1, libavif and libaom | avif_dec.mjs and avif_dec.wasm | Apache 2.0 and BSD notices in LICENSE-avif |
| meshoptimizer 0.25.0, Arseny Kapoulkine | meshopt_decoder.js | MIT |
| [ufbx 0.25.0](https://github.com/ufbx/ufbx/tree/29903ab594e6c569e41ec1bf683aff23a5356116), Samuli Raivio | ufbx.wasm | MIT, see LICENSE-ufbx and LICENSE-wasi |

To rebuild the FBX module, run `sh build.sh /path/to/ufbx` from
[ufbx](ufbx/) with Zig 0.14.1. The script checks the source hashes before
compiling the unmodified upstream C file and [bridge.c](ufbx/bridge.c).
The adapter [fbx.js](fbx.js) provides the only Wasm imports. It collects
typed vertex and animation data and passes the result to the glTF reader.
Each request creates a fresh module with a 512 MiB memory ceiling. The
decoder has no filesystem API. The host resolves any image sidecars.

The AVIF factory is saved with an .mjs extension. The host maps its ES module bindings to the shared CommonJS wrapper in memory. The AVIF test tile is a 12 by 8 solid image encoded with FFmpeg and libaom.

The tests use a triangle encoded with the corresponding Draco and meshoptimizer encoders and an 8 by 8 solid tile encoded with basisu 1.16.3.
