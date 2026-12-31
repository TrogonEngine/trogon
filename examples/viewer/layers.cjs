// After smoke.cjs, run node layers.cjs <web build> [webgl|webgpu].
// Compare the same material with shared and independent texture sources.
const {chromium} = require('playwright')
const {join} = require('node:path')
const {readFile, writeFile} = require('node:fs/promises')
const assert = require('node:assert/strict')

function fixture(glb, split) {
  const end = 20+glb.readUInt32LE(12)
  const g = JSON.parse(glb.toString('utf8',20,end))
  const bin = glb.subarray(end+8,end+8+g.buffers[0].byteLength)
  g.buffers[0].uri = 'data:application/octet-stream;base64,'+bin.toString('base64')
  g.scenes = [{nodes:[0]}]
  g.nodes = [{name:'All layers',mesh:0}]
  g.meshes = [g.meshes[0]]
  const ext = Object.assign({},...g.materials.map(m=>m.extensions))
  ext.KHR_materials_specular.specularTexture = {index:1}
  ext.KHR_materials_transmission.transmissionFactor = .22
  ext.KHR_materials_dispersion = {dispersion:.625}
  g.extensionsUsed.push('KHR_materials_dispersion')
  const m = g.materials[0]
  m.extensions = ext
  g.materials = [m]
  const p = m.pbrMetallicRoughness
  p.baseColorTexture = {index:1}
  p.metallicRoughnessTexture = {index:1}
  m.normalTexture = {index:2,scale:.45}
  m.emissiveTexture = {index:1}
  m.emissiveFactor = [.04,.06,.11]
  g.extensionsUsed.push('KHR_texture_transform')
  const images = g.images
  const textures = g.textures
  g.images = []
  g.textures = []
  g.samplers = [{wrapS:33648,wrapT:33071,magFilter:9728,minFilter:9987},{}]
  let slots = 0
  const seen = new Map()
  for (const obj of [p,m,...Object.values(ext)]) {
    for (const [key,info] of Object.entries(obj)) {
      if (!key.endsWith('Texture')) continue
      const src = textures[info.index].source
      // Keep the two colour maps together. Share a few data maps in
      // the control to stay within eight additional texture units.
      const source = key==='specularColorTexture' ? 6 : src
      const sampler = source % 2
      if (split || !seen.has(source)) {
        const index = g.images.push(images[source])-1
        g.textures.push({source:index,sampler})
        seen.set(source,index)
      }
      info.index = seen.get(source)
      info.extensions = {KHR_texture_transform:{scale:[1.1+slots*.08,1.4],offset:[-.3,.1],rotation:.013*slots}}
      slots++
    }
  }
  assert.equal(slots,17)
  return Buffer.from(JSON.stringify(g))
}

async function compare(images) {
  const pixels = await Promise.all(images.map(async data=>{
    const image = await createImageBitmap(await (await fetch('data:image/png;base64,'+data)).blob())
    const canvas = document.createElement('canvas')
    canvas.width = image.width
    canvas.height = image.height
    const ctx = canvas.getContext('2d')
    ctx.drawImage(image,0,0)
    return ctx.getImageData(0,0,image.width,image.height).data
  }))
  let sum=0, norm=0, total=0
  const [a,b] = pixels
  if (a.length!==640*512*4 || a.length!==b.length) throw Error("unexpected screenshot size")
  for (let i=0;i<a.length;i++) {
    if (i%4===3) continue
    sum += (a[i]-b[i])**2
    norm += (a[i]-a[4*(640*8+8)+i%4])**2
    total++
  }
  return {rms:Math.sqrt(sum/total)/255, contrast:Math.sqrt(norm/total)/255}
}

async function run() {
  const [root,renderer='webgl'] = process.argv.slice(2)
  const out = join(root,'..')
  const glb = await readFile(join(out,'chromium-webgl-finishes.glb'))
  const hardware = process.env.VIEWER_HARDWARE==='1'
  const prefix = 'chromium-'+(hardware?'hardware-':'')+renderer+'-layers'
  const args = hardware ? ['--enable-unsafe-webgpu','--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface'] :
    ['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser = await chromium.launch({args})
  try {
    const page = await browser.newPage({viewport:{width:640,height:512}})
    const errors = []
    page.on('pageerror',e=>{errors.push(e.message); console.error(e.message)})
    page.on('console',m=>{
      if (/INVALID_|GL_INVALID|uncaptured|panic:|ERROR:/.test(m.text()) || m.type()==='error') {
        console.error(m.text().slice(0,500))
        errors.push(m.text())
      }
    })
    await page.route('**/*',route=>{
      const file = new URL(route.request().url()).pathname.slice(1)||'index.html'
      if (!['index.html','webxr.js','gallery.js','wasm_exec.js','webgpu.wasm','webgpu.wasm.gz','viewer.wasm.gz','viewer.wasm'].includes(file)) return route.abort()
      return route.fulfill({path:join(root,file)})
    })
    await page.addInitScript(()=>{
      const proto = WebGL2RenderingContext.prototype
      const get = proto.getParameter, shader = proto.shaderSource
      proto.getParameter = function(key) {
        const value = get.call(this,key)
        return key===this.MAX_TEXTURE_IMAGE_UNITS ? Math.min(value,16) : value
      }
      window.usedAtlas = false
      proto.shaderSource = function(id,source) {
        if (source.includes('atlasSample(')) window.usedAtlas = true
        return shader.call(this,id,source)
      }
      if (globalThis.GPUAdapter) {
        const request = GPUAdapter.prototype.requestDevice
        GPUAdapter.prototype.requestDevice = async function(...args) {
          const device = await request.apply(this,args)
          device.addEventListener('uncapturederror',e=>console.error(e.error.message))
          return device
        }
      }
    })
    await page.goto('http://localhost/?embed&renderer='+renderer)
    await page.waitForFunction(()=>window.trogon?.stats().Frames>=1)
    assert.equal(await page.getAttribute('body','data-renderer'),renderer)
    const frames = []
    for (const split of [false,true]) {
      const name = split ? 'layers.gltf' : 'shared.gltf'
      const buffer = fixture(glb,split)
      if (split) await writeFile(join(out,name),buffer)
      const before = await page.evaluate(()=>window.trogon.stats().Frames)
      await page.setInputFiles('#file',{name,buffer,mimeType:'model/gltf+json'})
      try {
        await page.waitForFunction(({name,before})=>document.querySelector('#imported').textContent===name &&
          window.trogon.stats().Frames>before && window.trogon.stats().Instances===1,{name,before},{timeout:60000})
      } catch(e) {
        console.error(await page.textContent('#status'))
        throw e
      }
      await page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve()))))
      if (renderer==='webgl') assert.equal(await page.evaluate(()=>window.usedAtlas),split)
      const frame = await page.screenshot({timeout:60000,path:join(out,prefix+(split?'':'-shared')+'.png')})
      frames.push(frame.toString('base64'))
      if (split) {
        const saved=await page.evaluate(async()=>{
          const bytes=window.trogon.export()
          return new Promise((resolve,reject)=>{
            const reader=new FileReader()
            reader.onerror=()=>reject(reader.error)
            reader.onload=()=>resolve(reader.result.split(',')[1])
            reader.readAsDataURL(new Blob([bytes]))
          })
        })
        await writeFile(join(out,prefix+'.glb'),Buffer.from(saved,'base64'))
      }
    }
    const result = await page.evaluate(compare,frames)
    console.log(JSON.stringify({renderer,...result}))
    assert.deepEqual(errors,[])
    assert(result.contrast>.03 && result.rms<.015)
  } finally {
    await browser.close()
  }
}
run().catch(e=>{console.error(e);process.exitCode=1})
