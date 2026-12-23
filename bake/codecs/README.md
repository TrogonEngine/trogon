# Offline decoders

These distributed files are unmodified. Only the asset baker runs them.
Go embeds them so installation needs Node.js but no npm packages or network.

| Source package | Files | License |
| --- | --- | --- |
| draco3d 1.5.7, Google Draco team | draco_decoder_nodejs.js and draco_decoder.wasm | Apache 2.0 |
| three 0.180.0, examples/jsm/libs/basis, Binomial LLC | basis_transcoder.js and basis_transcoder.wasm | Apache 2.0 |
| meshoptimizer 0.25.0, Arseny Kapoulkine | meshopt_decoder.js | MIT |

The tests use a triangle encoded with the corresponding Draco and meshoptimizer encoders and an 8 by 8 solid tile encoded with basisu 1.16.3.
