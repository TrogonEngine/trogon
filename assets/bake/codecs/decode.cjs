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
