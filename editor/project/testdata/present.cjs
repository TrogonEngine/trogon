// Run against the embedded presenter. This device returns padded rows
// and lets the test reconfigure while the first mapping is in flight.
const assert = require("node:assert/strict")
const GPUTextureUsage = {RENDER_ATTACHMENT:16, COPY_SRC:1}
const GPUBufferUsage = {COPY_DST:8, MAP_READ:1}
const GPUMapMode = {READ:1}
let texture = {width:2, height:2, format:"bgra8unorm"}
let usage, pixels, submitted=0, destroyed=0, removed=0, unblock
const context = {
  configure(config) { usage = config.usage },
  getCurrentTexture() { return texture }
}
const device = {
  lost: new Promise(()=>{}),
  createBuffer({size}) {
    const data = new Uint8Array(size)
    return {
      data,
      mapAsync() { if(submitted===2) return new Promise(resolve=>{unblock=resolve}) },
      getMappedRange() { return data.buffer },
      unmap() {},
      destroy() { destroyed++ }
    }
  },
  createCommandEncoder() {
    return {
      copyTextureToBuffer({texture},{buffer,bytesPerRow}) {
        assert.equal(bytesPerRow%256,0)
        for(let y=0; y<texture.height; y++) {
          buffer.data.set([7,9,11+y,255], y*bytesPerRow)
        }
      },
      finish() {}
    }
  },
  queue:{submit(){submitted++}}
}
const paint = {
  createImageData(width,height) { return {width,height,data:new Uint8ClampedArray(width*height*4)} },
  putImageData(image) { pixels=image.data }
}
const output = {style:{},setAttribute(){},getContext(){return paint},remove(){removed++}}
const document = {createElement(){return output}}
const input = {style:{opacity:".9"},getContext(){return context},after(){}}
const next = () => new Promise(resolve=>setImmediate(resolve))
async function test() {
  const original = context.getCurrentTexture
  const status = {}
  const stop = copyPresentation(input,status)
  context.configure({device})
  assert.equal(usage,17)
  context.getCurrentTexture()
  context.getCurrentTexture()
  await next()
  assert.equal(submitted,1)
  assert.equal(output.hidden,false)
  assert.equal(input.style.opacity,"0")
  assert.equal(output.style.pointerEvents,"none")
  assert.deepEqual([...pixels],[11,9,7,255,0,0,0,0,12,9,7,255,0,0,0,0])
  context.getCurrentTexture()
  await next()
  context.configure({device,usage:20})
  assert.equal(usage,21)
  texture = {width:64,height:1,format:"rgba8unorm"}
  context.getCurrentTexture()
  await next()
  unblock()
  await next()
  assert.equal(output.width,64)
  assert.equal(output.height,1)
  assert.deepEqual([...pixels.slice(0,4)],[7,9,11,255])
  assert.equal(status.textContent,undefined)
  stop()
  stop()
  assert.equal(removed,1)
  assert.equal(destroyed,2)
  assert.equal(context.getCurrentTexture,original)
  assert.equal(input.style.opacity,".9")
}
test().catch(e=>{console.error(e);process.exitCode=1})
