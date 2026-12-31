// Run with node startup.cjs before-build after-build [samples per build].
// Each sample starts a fresh Chromium and waits for a captured frame.
const {chromium} = require('playwright')
const {join} = require('node:path')
const assert = require('node:assert/strict')

async function sample(root) {
  const browser = await chromium.launch({args:['--disable-gpu-shader-disk-cache','--enable-unsafe-webgpu','--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']})
  try {
    const page = await browser.newPage({viewport:{width:1080,height:720}})
    const errors = []
    page.on('pageerror',e=>errors.push(e.message))
    await page.route('**/*', route=>{
      const file = new URL(route.request().url()).pathname.slice(1)||'index.html'
      if (!['index.html','webxr.js','gallery.js','wasm_exec.js','webgpu.wasm','webgpu.wasm.gz'].includes(file)) return route.abort()
      return route.fulfill({path:join(root,file)})
    })
    await page.addInitScript(()=>{
      const counters = {createShaderModule:0,createRenderPipeline:0}
      window.counts = counters
      for (const key of Object.keys(counters)) {
        const fn = GPUDevice.prototype[key]
        GPUDevice.prototype[key] = function(...args) {
          if (window.started) counters[key]++
          return fn.apply(this,args)
        }
      }
    })
    await page.goto('http://localhost/?renderer=webgpu')
    await page.waitForFunction(()=>window.trogon?.stats().Frames>=1)
    assert.equal(await page.getAttribute('body','data-renderer'),'webgpu')
    const adapter = await page.evaluate(async()=>{
      const {info} = await navigator.gpu.requestAdapter()
      return [info.vendor, info.architecture, info.isFallbackAdapter]
    })
    const radio = await page.screenshot()
    const time = performance.now()
    await page.evaluate(()=>{
      window.started = true
      window.trogon.example('finishes')
    })
    await page.waitForFunction(()=>window.trogon.stats().Instances===10, null, {timeout:90000})
    const submitted = Math.round(performance.now()-time)
    const picture = await page.screenshot({timeout:90000})
    const captured = Math.round(performance.now()-time)
    assert(!picture.equals(radio))
    assert.equal(adapter[2],false)
    assert.deepEqual(errors,[])
    return {adapter, submitted, captured, ...await page.evaluate(()=>window.counts)}
  } finally {
    await browser.close()
  }
}

async function run() {
  const [before,after,n='3'] = process.argv.slice(2)
  const report = {}
  for (let i=0; i<Number(n); i++) {
    for (const root of i%2 ? [after,before] : [before,after]) {
      const result = await sample(root)
      console.error(root,result.captured,'ms')
      report[root] ||= []
      report[root].push(result)
    }
  }
  console.log(JSON.stringify(report,null,2))
}
run().catch(e=>{console.error(e); process.exitCode=1})
