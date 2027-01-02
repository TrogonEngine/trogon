// Run with Playwright and a directory produced by build-web.sh.
const { chromium, firefox, webkit } = require('playwright')
const { createServer } = require('node:http')
const { readFile, writeFile } = require('node:fs/promises')
const { join } = require('node:path')
const assert = require('node:assert/strict')

// Four vertices, each with position, normal, tangent and UV. Pad
// three-component attributes to a word, as required for vertex data.
function quantizedStrip() {
  const bytes = Buffer.from([
    -127,-127,0,0, 127,-127,0,0, -127,127,0,0, 127,127,0,0,
    0,0,127,0, 0,0,127,0, 0,0,127,0, 0,0,127,0,
    0,127,0,-127, 0,127,0,-127, 0,127,0,-127, 0,127,0,-127,
    0,0,0,0, 1,0,0,0, 0,1,0,0, 1,1,0,0
  ])
  const extensions=['KHR_mesh_quantization']
  return Buffer.from(JSON.stringify({
    asset:{version:'2.0'}, extensionsUsed:extensions,extensionsRequired:extensions,
    scene:0,scenes:[{nodes:[0]}],nodes:[{mesh:0}],
    buffers:[{uri:'data:application/octet-stream;base64,'+bytes.toString('base64'),byteLength:bytes.length}],
    bufferViews:[0,1,2,3].map(i=>({buffer:0,byteOffset:i*16,byteLength:16,byteStride:4,target:34962})),
    accessors:['VEC3','VEC3','VEC4','VEC2'].map((type,i)=>({
      type, bufferView:i, count:4, componentType:5120, normalized:i!==3,
      ...(i===0?{min:[-127,-127,0],max:[127,127,0]}:{})
    })),
    meshes:[{primitives:[{mode:5,attributes:{POSITION:0,NORMAL:1,TANGENT:2,TEXCOORD_0:3}}]}]
  }))
}

// Animate color and two UV sets without moving any positions.
function colorWave() {
  const doc=JSON.parse(quantizedStrip())
  let bin=Buffer.from(doc.buffers[0].uri.split(',')[1],'base64')
  const add=(type,rows)=>{
    const data=Buffer.from(new Float32Array(rows.flat()).buffer)
    const view=doc.bufferViews.push({buffer:0,byteOffset:bin.length,byteLength:data.length})-1
    bin=Buffer.concat([bin,data])
    return doc.accessors.push({type,bufferView:view,count:rows.length,componentType:5126})-1
  }
  const p=doc.meshes[0].primitives[0]
  const colors=[[1,.025,0,1],[1,.35,0,1],[.8,.015,.1,1],[1,.65,.03,1]]
  p.attributes.COLOR_0=add('VEC4',colors)
  p.attributes.TEXCOORD_1=add('VEC2',[[0,0],[1,0],[0,1],[1,1]])
  p.targets=[{TEXCOORD_0:add('VEC2',Array(4).fill([.5,-.25])),
    TEXCOORD_1:add('VEC2',Array(4).fill([0,.25])),
    COLOR_0:add('VEC3',colors.map(([r,g,b])=>[.02-r,.76-g,1-b]))}]
  p.material=0
  doc.materials=[{extensions:{KHR_materials_unlit:{}}}]
  doc.extensionsUsed.push('KHR_materials_unlit')
  doc.meshes[0].weights=[0]
  doc.nodes[0].name='Lagoon'
  const input=add('SCALAR',[0,1,2]), output=add('SCALAR',[0,1,0])
  doc.accessors[input].min=[0]
  doc.accessors[input].max=[2]
  doc.animations=[{name:'Tide',samplers:[{input,output,interpolation:'LINEAR'}],
    channels:[{sampler:0,target:{node:0,path:'weights'}}]}]
  doc.buffers[0]={byteLength:bin.length,uri:'data:application/octet-stream;base64,'+bin.toString('base64')}
  return Buffer.from(JSON.stringify(doc))
}

async function run() {
  const [root, engine = 'chromium', renderer = 'webgl'] = process.argv.slice(2)
  const files = new Set(['index.html', 'webxr.js','gallery.js', 'wasm_exec.js', 'viewer.wasm', 'viewer.wasm.gz', 'webgpu.wasm','webgpu.wasm.gz'])
  let exported
  const bundle=new Map()
  const server = createServer(async (req, res) => {
    const file = new URL(req.url, 'http://localhost').pathname.slice(1) || 'index.html'
    if (bundle.has(file)) return res.end(bundle.get(file))
    if (file === 'sample.glb' && exported) return res.end(exported)
    if (file === 'studio.hdr') {
      return res.end(Buffer.concat([Buffer.from('#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 2 +X 4\n'), Buffer.alloc(32, 128)]))
    }
    if (!files.has(file)) return res.writeHead(404).end()
    try {
      const data = await readFile(join(root, file))
      const type = file.endsWith('.wasm') ? 'application/wasm' : file.endsWith('.js') ? 'text/javascript' : 'text/html'
      res.writeHead(200, {'Content-Type':type})
      res.end(data)
    } catch { res.writeHead(404).end() }
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  let browser
  try {
    const hardware=process.env.VIEWER_HARDWARE==='1'
    const args = hardware
      ? ['--enable-unsafe-webgpu','--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']
      : ['--enable-unsafe-swiftshader','--enable-unsafe-webgpu','--use-angle=swiftshader']
    const options = engine === 'chromium' ? {args} : {}
    if(process.env.VIEWER_BROWSER) options.executablePath=process.env.VIEWER_BROWSER
    browser = await ({chromium,firefox,webkit})[engine].launch(options)
    const page = await browser.newPage({viewport:{width:1080,height:720}})
    await page.addInitScript(() => {
      globalThis.shaderCompiles=0
      for(const [proto,key] of [[globalThis.WebGL2RenderingContext?.prototype,'compileShader'],[globalThis.GPUDevice?.prototype,'createShaderModule']]){
        if(!proto?.[key])continue
        const fn=proto[key]
        proto[key]=function(...args){globalThis.shaderCompiles++;return fn.apply(this,args)}
      }
      const proto = globalThis.WebGL2RenderingContext?.prototype
      if (!proto) return
      const draw = proto.drawElementsInstanced
      globalThis.deformCalls = {buffers:0, palettes:0, weights:0}
      for (const name of ['bufferSubData','texSubImage2D','uniform1fv']) {
        const original=proto[name]
        proto[name]=function(...args) {
          if (name==='bufferSubData' && args[0]===this.ARRAY_BUFFER) deformCalls.buffers++
          if (name==='texSubImage2D' && args[4]===4 && args[7]===this.FLOAT) deformCalls.palettes++
          if (name==='uniform1fv' && args[1].length<=16) deformCalls.weights++
          return original.apply(this,args)
        }
      }
      globalThis.largestBatch = 0
      proto.drawElementsInstanced = function(...args) {
        globalThis.largestBatch = Math.max(globalThis.largestBatch, args[4])
        return draw.apply(this, args)
      }
    })
    const errors = []
    page.on('pageerror', err => { console.error(err.message); errors.push(err.message) })
    page.on('console', msg => {if(msg.type() !== 'warning'||/INVALID_/.test(msg.text()))console.log(msg.text().slice(0,200))})
    const url = 'http://127.0.0.1:' + server.address().port + '/?renderer=' + renderer
    const prefix = engine + (hardware?'-hardware-':'-') + renderer
    await page.goto(url)
    const ready = () => page.waitForFunction(() => document.querySelector('#fps').textContent.includes('fps'),null,{timeout:45000})
    await ready()
    const activeRenderer=await page.getAttribute('body','data-renderer')
    console.log('Active renderer',activeRenderer)
    if(hardware) {
      const adapter=await page.evaluate(async()=>{
        if(document.body.dataset.renderer==='webgpu') {
          const gpu=await navigator.gpu.requestAdapter()
          const {vendor,architecture,device,description,isFallbackAdapter}=gpu.info
          return {vendor,architecture,device,description,isFallbackAdapter}
        }
        const gl=document.querySelector('canvas').getContext('webgl2')
        const ext=gl.getExtension('WEBGL_debug_renderer_info')
        return ext?gl.getParameter(ext.UNMASKED_RENDERER_WEBGL):'unknown'
      })
      console.log('Hardware adapter',adapter)
      assert.equal(activeRenderer,renderer)
      assert.doesNotMatch(JSON.stringify(adapter),/unknown|llvmpipe|swiftshader|"isFallbackAdapter":true/i)
    }
    // The first render of a new WebGPU material may compile several pipelines.
    const frameTimeout = activeRenderer === 'webgpu' ? 90000 : 30000
    const screenshot = name => page.screenshot({path:join(root, '..', prefix+'-'+name+'.png'),timeout:frameTimeout})
    await screenshot('radio')
    const canvas = page.locator('canvas')
    const box = await canvas.boundingBox()
    const x = box.x + box.width/2, y = box.y + box.height/2
    const picture = () => page.screenshot({clip:box})
    const downloadFrom = async action => {
      const [item] = await Promise.all([page.waitForEvent('download'),page.click('#'+action)])
      const path=await item.path()
      assert(path,await item.failure() || 'No download path')
      const buffer=await readFile(path)
      console.log('Downloaded',item.suggestedFilename(),buffer.length)
      return buffer
    }
    if(process.argv[5]==='vertices'){
      await page.locator('#playground summary').click()
      await require('./vertex.cjs')(page,root,prefix,activeRenderer,frameTimeout,screenshot,downloadFrom)
      assert.deepEqual(errors,[])
      return
    }
    if(process.argv[5]==='textures'){
      await page.locator('#playground summary').click()
      await require('./texture.cjs')(page,root,prefix,frameTimeout,screenshot,downloadFrom)
      assert.deepEqual(errors,[])
      return
    }
    assert.deepEqual(await page.evaluate(()=>window.trogon.variants()),['Lagoon','Midnight'])
    const before = await picture()
    const changeVariant=async index=>{
      const frame=await page.evaluate(()=>window.trogon.stats().Frames)
      await page.evaluate(i=>window.trogon.variant(i),index)
      await page.waitForFunction(f=>window.trogon.stats().Frames>f,frame)
    }
    await changeVariant(1)
    assert(!before.equals(await picture()),'Material variant did not change the frame')
    assert.equal(await page.inputValue('#paint'),'#176965')
    await screenshot('lagoon')
    await page.evaluate(()=>{
      const paint=document.querySelector('#paint')
      paint.value='#356677'
      paint.dispatchEvent(new Event('input'))
    })
    const variantGLB = await downloadFrom('save')
    await writeFile(join(root,'..',prefix+'-variants.glb'),variantGLB)
    await page.setInputFiles('#file',{name:'variants.glb',mimeType:'model/gltf-binary',buffer:variantGLB})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='variants.glb')
    assert.equal(await page.inputValue('#paint'),'#ed5325')
    await changeVariant(2)
    assert.equal(await page.inputValue('#paint'),'#253049')
    await changeVariant(1)
    assert.equal(await page.inputValue('#paint'),'#356677')
    await changeVariant(0)
    assert.equal(await page.inputValue('#paint'),'#ed5325')
    await page.selectOption('#scene','radio')
    console.log('Material variant selection, edits and round trip passed')
    await page.mouse.click(x,y)
    await page.waitForTimeout(200)
    assert.notEqual(await page.locator('#selection').textContent(),'Select a part')
    await page.mouse.move(x,y)
    await page.mouse.down()
    await page.mouse.move(x+115,y+40,{steps:8})
    await page.mouse.up()
    await page.mouse.wheel(0,120)
    await page.waitForTimeout(350)
    assert(!before.equals(await picture()),'Orbit or zoom should change the frame')
    await page.click('#reset')
    await page.click('#spin')
    await page.waitForTimeout(150)
    await page.click('#spin')
    await page.selectOption('#scene','robot')
    assert.deepEqual(await page.evaluate(()=>window.trogon.variants()),[])
    console.log('Robot loaded',await page.textContent('#status'))
    await page.waitForFunction(() => Number(document.querySelector('#seek').value)>0.04)
    await page.click('#play')
    assert.equal(await page.textContent('#play'),'Play')
    const seek = async t => {
      await page.locator('#seek').evaluate((el,v) => {el.value=v;el.dispatchEvent(new Event('input'))},t)
      await page.waitForTimeout(300)
    }
    await seek(0)
    console.log('Paused',await page.textContent('#status'))
    const rest = await picture()
    const checkpoint=()=>page.evaluate(()=>({...globalThis.deformCalls}))
    const checkDeformation=async (before,channel)=>{
      if (activeRenderer!=='webgl') return
      const after=await checkpoint()
      assert.equal(after.buffers-before.buffers,0,'Vertex buffer rewritten during animation')
      assert(after[channel]>before[channel],channel+' did not reach the GPU')
      console.log('WebGL animation',channel,'updated with zero vertex buffer rewrites')
    }
    const robotStart=await checkpoint()
    await seek(.6)
    await checkDeformation(robotStart,'palettes')
    assert(!rest.equals(await picture()),'The skinned geometry must move when seeking')
    await page.selectOption('#clip',{label:'Wave'})
    await page.waitForTimeout(350)
    await page.click('#play')
    await seek(1.2)
    await screenshot('robot')
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait','Profile'])
    const fromOrbit=await picture()
    await page.evaluate(()=>window.trogon.camera(1))
    await page.waitForTimeout(250)
    const portrait=await picture()
    assert(!fromOrbit.equals(portrait),'Embedded camera did not change the frame')
    assert(await page.evaluate(()=>window.trogon.pick(0,0)))
    await screenshot('portrait')
    await page.uncheck('#nodeLights')
    await page.waitForTimeout(250)
    assert(!portrait.equals(await picture()),'Model lights did not change the frame')
    await page.check('#nodeLights')
    await page.selectOption('#camera',{label:'Profile'})
    await page.waitForTimeout(250)
    assert(await page.isChecked('#ortho'))
    assert(await page.evaluate(()=>window.trogon.pick(0,0)))
    await screenshot('profile')
    await page.evaluate(()=>window.trogon.camera(0))
    await page.waitForTimeout(250)
    assert(!await page.isDisabled('#ortho'))
    if (await page.getAttribute('body','data-renderer') === 'webgl') {
      const shadowed = await picture()
      await page.uncheck('#shadows')
      await page.waitForTimeout(250)
      assert(!shadowed.equals(await picture()), 'Toggling the sun shadow must affect the rendered pixels')
      await page.check('#shadows')
    }
    await page.check('#ortho')
    await page.waitForTimeout(250)
    await screenshot('ortho')
    await page.uncheck('#ortho')
    for (const action of ['pose','save']) {
      const buffer = await downloadFrom(action)
      const model = JSON.parse(buffer.toString('utf8',20,20+buffer.readUInt32LE(12)))
      if(action==='pose'){
        assert.equal(model.animations,undefined)
        assert.equal(model.skins,undefined)
      }else{
        assert.equal(model.animations.length,2)
        assert.equal(model.cameras.length,2)
        assert.equal(model.extensions.KHR_lights_punctual.lights.length,3)
        assert.equal(model.skins[0].joints.length,6)
        await writeFile(join(root,'..',prefix+'-robot.glb'),buffer)
        await page.setInputFiles('#file',{name:'robot.glb',mimeType:'model/gltf-binary',buffer})
        await page.waitForFunction(()=>document.querySelector('#imported').textContent==='robot.glb')
        await page.waitForFunction(()=>Number(document.querySelector('#seek').value)>.04)
        assert.equal(await page.locator('#clip option').count(),2)
        assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait','Profile'])
      }
    }
    await page.locator('#exports summary').click()
    const json = await downloadFrom('gltf')
    await writeFile(join(root,'..',prefix+'-robot.gltf'),json)
    const documentModel = JSON.parse(json)
    assert.equal(documentModel.animations.length,2)
    assert.equal(documentModel.cameras.length,2)
    const embedded=documentModel.buffers[0]
    assert.match(embedded.uri,/^data:application\/.*;base64,/)
    const bin=Buffer.from(embedded.uri.split(',')[1],'base64')
    assert.equal(bin.length,embedded.byteLength)
    const img=documentModel.images[0]
    const view=documentModel.bufferViews[img.bufferView]
    const png=bin.subarray(view.byteOffset||0,(view.byteOffset||0)+view.byteLength)
    delete img.bufferView
    img.uri='maps/pip%20color.png'
    embedded.uri='./robot.bin'
    const modelFile={name:'split.gltf',mimeType:'model/gltf+json',buffer:Buffer.from(JSON.stringify(documentModel))}
    await page.setInputFiles('#file',modelFile)
    await page.waitForFunction(()=>document.querySelector('#status').textContent.includes('robot.bin'))
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait','Profile'])
    await page.setInputFiles('#file',[
      {name:'robot.bin',mimeType:'application/octet-stream',buffer:bin},modelFile,
      {name:'pip color.png',mimeType:'image/png',buffer:png}
    ])
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='split.gltf')
    assert.equal(await page.locator('#clip option').count(),2)
    bundle.set('assets/robot.gltf',Buffer.from(JSON.stringify(documentModel)))
    bundle.set('assets/robot.bin',bin)
    bundle.set('assets/maps/pip%20color.png',png)
    await page.evaluate(()=>window.trogon.load('assets/robot.gltf?revision=1'))
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='Imported model')
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait','Profile'])
    assert.equal(await page.locator('#clip option').count(),2)
    console.log('glTF sidecars loaded from files and URL')
    const raycast=await require('./raycast.cjs')(page)
    await writeFile(join(root,'..',prefix+'-raycast.json'),JSON.stringify(raycast,null,2)+'\n')
    await page.evaluate(()=>window.trogon.render({meshes:[{kind:'box',name:'Cube'}]}))
    const obj=await downloadFrom('obj'), stl=await downloadFrom('stl'), ply=await downloadFrom('ply')
    assert.equal(obj.toString().match(/^f /gm).length,12)
    assert.equal(stl.length,84+50*12)
    assert.equal(stl.readUInt32LE(80),12)
    await writeFile(join(root,'..',prefix+'-cube.obj'),obj)
    await writeFile(join(root,'..',prefix+'-cube.stl'),stl)
    await writeFile(join(root,'..',prefix+'-cube.ply'),ply)
    assert.equal(await page.evaluate(()=>window.trogon.export('stl').byteLength),stl.length)
    await page.locator('#exports summary').click()
    for (const [name,buffer] of [['cube.obj',obj],['cube.stl',stl],['cube.ply',ply]]) {
      await page.setInputFiles('#file',{name,buffer,mimeType:'application/octet-stream'})
      await page.waitForFunction(n=>document.querySelector('#imported').textContent===n,name)
      assert.equal(await page.textContent('#status'),'1 mesh · 12 triangles')
      assert(await page.evaluate(()=>window.trogon.pick(0,0)))
    }
    await page.setInputFiles('#file',[
      {name:'painted.obj',mimeType:'text/plain',buffer:Buffer.concat([Buffer.from('mtllib colors.mtl\nusemtl Teal\n'),obj])},
      {name:'colors.mtl',mimeType:'text/plain',buffer:Buffer.from('newmtl Teal\nKd 0 1 1\nmap_Kd maps/pip%20color.png\n')},
      {name:'pip color.png',mimeType:'image/png',buffer:png}
    ])
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='painted.obj')
    assert.equal(await page.inputValue('#paint'),'#00ffff')
    console.log('OBJ, MTL and binary STL loaded')
    const vesselFiles=await Promise.all(['vessel.obj','vessel.mtl','maps/glaze tile.png'].map(async name=>({
      name:name.split('/').pop(), mimeType:'application/octet-stream',
      buffer:await readFile(join(__dirname,'../../graphics/scene3d/testdata',name))
    })))
    await page.setInputFiles('#file',vesselFiles)
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    assert.equal(await page.textContent('#imported'),'vessel.obj',await page.textContent('#status'))
    assert.equal(await page.textContent('#status'),'7 meshes · 4464 triangles')
    await page.waitForFunction(()=>window.trogon.stats().Triangles===4464)
    await screenshot('vessel')
    const vaseGLB=await downloadFrom('save')
    const vase=JSON.parse(vaseGLB.toString('utf8',20,20+vaseGLB.readUInt32LE(12)))
    const porcelain=vase.materials.find(m=>m.normalTexture)
    const pbr=porcelain.pbrMetallicRoughness
    const mapping=t=>t.extensions.KHR_texture_transform
    assert.equal(porcelain.normalTexture.scale.toFixed(1),'1.3')
    assert.deepEqual(mapping(pbr.baseColorTexture).scale,[16,16])
    assert.deepEqual(mapping(pbr.baseColorTexture).offset,[.25,-14.875])
    assert.deepEqual(mapping(pbr.metallicRoughnessTexture),mapping(pbr.baseColorTexture))
    assert.deepEqual(mapping(porcelain.normalTexture).scale,[-16,16])
    assert.equal(vase.images.length,3)
    assert(vase.meshes.some(mesh=>mesh.primitives[0].attributes.TANGENT!==undefined))
    await writeFile(join(root,'..',prefix+'-vessel.glb'),vaseGLB)
    console.log('OBJ texture options, height normals and metallic-roughness packing passed')
    await page.evaluate(()=>window.trogon.render({meshes:[{kind:'box',name:'Cube'}]}))
    assert.equal(await page.evaluate(()=>window.trogon.pick(0,0).name),'Cube')
    await page.selectOption('#mode','move')
    await page.mouse.move(x,y)
    await page.mouse.down()
    await page.mouse.move(x+260,y+73,{steps:3})
    await page.mouse.up()
    await page.selectOption('#mode','')
    assert.notEqual(await page.evaluate(()=>window.trogon.pick(0,0)?.name),'Cube')
    await page.locator('#playground summary').click()
    assert.equal(await page.locator('#study optgroup option').count(),112)
    await page.selectOption('#study',{label:'Double helix'})
    await page.waitForTimeout(250)
    assert.match(await page.textContent('#status'),/^90 meshes/)
    await screenshot('helix')
    await page.selectOption('#study',{label:'Fog and shafts'})
    await page.waitForTimeout(250)
    await screenshot('fog')
    await page.click('#apply')
    await page.click('#nodes')
    await page.click('#addNode')
    await page.locator('#steps .block:last-child select').first().selectOption('abs')
    assert.equal(await page.locator('#steps .block').count(),4)
    await page.click('#undoNode')
    await page.waitForTimeout(250)
    await screenshot('graph')
    assert.equal(await page.textContent('#notice'),'')
    // Live inputs must repaint the existing material without a new program.
    await page.selectOption('#study',{label:'Opal'})
    await page.waitForFunction(()=>window.trogon.shaderTime().seconds>0)
    await page.evaluate(()=>window.trogon.shaderTime(1))
    assert.equal(await page.textContent('#shaderPlay'),'Play')
    assert.equal(await page.locator('#shaderSlot option').count(),4)
    await page.locator('aside').evaluate(el=>el.scrollTop=0)
    const region={x:306,y:194,width:220,height:206}
    const crop=()=>page.screenshot({clip:region,timeout:frameTimeout})
    // Some graphics backends build the pipeline after the first draw.
    const untilChanged=async previous=>{
      const end=Date.now()+frameTimeout
      do {
        await page.waitForTimeout(220)
        const next=await crop()
        if(!previous.equals(next))return next
      } while(Date.now()<end)
      throw Error('Shader input did not change the rendered frame')
    }
    await page.waitForTimeout(activeRenderer==='webgpu'?2500:450)
    await page.evaluate(()=>window.trogon.shaderTime(1.75))
    await page.waitForTimeout(420)
    const a=await crop()
    await page.evaluate(()=>window.trogon.shaderTime(1))
    await untilChanged(a)
    await page.waitForTimeout(380)
    await screenshot('opal')
    const opal=await crop()
    const compiled=await page.evaluate(()=>globalThis.shaderCompiles)
    const tint=[.5,.0078125,.9375,1]
    assert.deepEqual(await page.evaluate(value=>window.trogon.uniform(1,value),tint),tint)
    await page.selectOption('#shaderSlot','1')
    assert.equal(await page.inputValue('#shaderX'),'0.5')
    await untilChanged(opal)
    await page.waitForTimeout(250)
    const recolored=await crop()
    await page.evaluate(()=>window.trogon.shaderTime(3.25))
    await untilChanged(recolored)
    await page.waitForTimeout(300)
    const edited=await crop()
    assert.equal(await page.evaluate(()=>globalThis.shaderCompiles),compiled)
    const savedStudy=await downloadFrom('saveStudy')
    const settings=JSON.parse(savedStudy)
    assert.equal(settings.shaderTime,3.25)
    assert(settings.shaderPaused && settings.meshes[0].graph.outputs.color>0)
    assert.deepEqual(settings.uniforms[1],tint)
    await writeFile(join(root,'..',prefix+'-opal.scene'),savedStudy)
    await page.selectOption('#scene','radio')
    assert(await page.isHidden('#shaderPanel'))
    await page.setInputFiles('#studyFile',{name:'opal.scene',mimeType:'application/json',buffer:savedStudy})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='Opal')
    assert.deepEqual(await page.evaluate(()=>window.trogon.shaderTime()),{seconds:3.25,paused:true})
    assert.deepEqual(await page.evaluate(()=>window.trogon.uniform(1)),tint)
    await page.waitForTimeout(activeRenderer==='webgpu'?1200:470)
    const restored=await crop()
    const error=await require('./texture.cjs').frameError(page,edited,restored)
    assert(error<.005,'Reopened study mismatch '+error)
    await page.click('#shaderPlay')
    await page.waitForFunction(()=>window.trogon.shaderTime().seconds>3.25)
    await page.click('#shaderPlay')
    assert(await page.evaluate(()=>window.trogon.shaderTime().paused))
    assert.equal(await page.evaluate(()=>{
      const t=window.trogon
      let rejected=0
      for(const bad of [()=>t.uniform(16),()=>t.uniform(0,[1,2,3,NaN]),()=>t.shaderTime(Infinity),()=>t.graph(g=>({color:g.dot(g.uv())}))]){
        try{bad()}catch{rejected++}
      }
      const graph=t.graph(g=>({color:g.mix(g.vec3(0,0,1),g.xyz(g.uniform(1)),g.sin(g.time()))}))
      if(graph.nodes.length!==8)throw Error('Expected eight unique nodes, got '+graph.nodes.length)
      return rejected
    }),4)
    console.log('Live shader changed color and time with zero recompiles, study reload RMS',error)
    await require('./texture.cjs')(page,root,prefix,frameTimeout,screenshot,downloadFrom)
    await page.locator('#playground summary').click()
    for (const name of ['columns','grid','finishes','monitor','aurora','knot','vases']) {
      console.log('Loading',name)
      // Record the last frame in the change event itself. A previous scene
      // can be animating continuously until the selection takes effect.
      await page.locator('#scene').evaluate(el=>el.addEventListener('change',()=>{
        window.beforeScene=window.trogon.stats().Frames
      },{capture:true,once:true}))
      await page.selectOption('#scene',name)
      await page.waitForFunction(() => {
        const stats=window.trogon.stats()
        return stats.Frames>window.beforeScene && stats.Instances>0
      },null,{timeout:frameTimeout})
      // Give the browser compositor a chance to present the completed frame.
      await page.evaluate(()=>new Promise(done=>requestAnimationFrame(()=>requestAnimationFrame(()=>done()))))
      if (name === 'columns' && await page.getAttribute('body','data-renderer') === 'webgl') {
        await page.waitForFunction(() => globalThis.largestBatch === 2304)
        const stats=await page.evaluate(()=>window.trogon.stats())
        assert.equal(stats.Instances,2304)
        assert.equal(stats.Draws,2)
        await page.evaluate(()=>window.trogon.orbit(.001,0))
        await page.waitForFunction(frame=>window.trogon.stats().Frames>frame,stats.Frames)
        assert.equal(await page.evaluate(()=>window.trogon.stats().UploadBytes),0)
      }
      await screenshot(name)
      if(name==='aurora') {
        const stats=await page.evaluate(()=>window.trogon.stats())
        assert.equal(stats.Triangles,0)
        assert.equal(stats.Lines,13883)
        assert(stats.Points>1000)
        assert.equal(await page.textContent('#widthLabel'),'Line width')
        assert.equal(await page.isVisible('#metal'),false)
        await page.locator('#stroke').evaluate(el=>{el.value='6'; el.dispatchEvent(new Event('input'))})
        await page.waitForFunction(f=>window.trogon.stats().Frames>f,stats.Frames)
        const buffer=await downloadFrom('save')
        const doc=JSON.parse(buffer.toString('utf8',20,20+buffer.readUInt32LE(12)))
        assert.deepEqual([...new Set(doc.meshes.map(m=>m.primitives[0].mode))].sort(),[0,1,2,3])
        assert.equal(doc.materials[0].extras.trogon.lineWidth,6)
        await writeFile(join(root,'..',prefix+'-aurora.glb'),buffer)
        await page.locator('#exports summary').click()
        const json=await downloadFrom('gltf'), mixed=await downloadFrom('ply')
        await writeFile(join(root,'..',prefix+'-aurora.gltf'),json)
        await page.setInputFiles('#file',{name:'aurora.glb',mimeType:'model/gltf-binary',buffer})
        await page.waitForFunction(()=>document.querySelector('#imported').textContent==='aurora.glb')
        assert.equal(await page.inputValue('#stroke'),'6')
        await page.setInputFiles('#file',{name:'mixed.ply',mimeType:'application/octet-stream',buffer:mixed})
        await page.waitForFunction(()=>document.querySelector('#imported').textContent==='mixed.ply')
        assert.equal(await page.textContent('#status'),'2 meshes · '+stats.Lines+' lines · '+stats.Points+' points')
        await page.evaluate(()=>window.trogon.render({meshes:[{kind:'points',positions:[[-1,0,0],[0,0,0],[1,0,0]],colors:['#ff4400','#00ff44','#0044ff'],pointSize:16}]}))
        await page.waitForFunction(()=>window.trogon.stats().Points===3)
        const hit=await page.evaluate(()=>window.trogon.pick(0,0))
        assert.equal(hit.primitive,'points')
        assert.equal(hit.face,1)
        assert.equal(await page.textContent('#widthLabel'),'Point size')
        const cloud=await downloadFrom('ply')
        await writeFile(join(root,'..',prefix+'-cloud.ply'),cloud)
        await page.locator('#exports summary').click()
        await page.setInputFiles('#file',{name:'cloud.ply',mimeType:'application/octet-stream',buffer:cloud})
        await page.waitForFunction(()=>document.querySelector('#imported').textContent==='cloud.ply')
        assert.equal(await page.textContent('#status'),'1 mesh · 3 points')
        console.log('Aurora',stats.Points,'points and',stats.Lines,'segments')
      }
      if(name==='finishes') {
        const buffer=await downloadFrom('save')
        await writeFile(join(root,'..',prefix+'-finishes.glb'),buffer)
        const model=JSON.parse(buffer.toString('utf8',20,20+buffer.readUInt32LE(12)))
        assert(model.materials.some(m=>m.occlusionTexture))
        assert(model.materials.some(m=>m.extensions?.KHR_materials_clearcoat?.clearcoatNormalTexture))
        assert(model.materials.some(m=>m.extensions?.KHR_materials_iridescence?.iridescenceThicknessTexture))
        assert(model.samplers.some(s=>s.magFilter===9728 && s.wrapT===33071))
        await page.setInputFiles('#file',{name:'surfaces.glb',mimeType:'model/gltf-binary',buffer})
        await page.waitForFunction(()=>document.querySelector('#imported').textContent==='surfaces.glb')
        await page.waitForTimeout(300)
        await screenshot('maps')
      }
      assert(!/stopped/.test(await page.textContent('#status')),name+' failed to render')
      console.log(name, await page.locator('#status').textContent())
    }
    await page.locator('#paint').evaluate(el => { el.value = '#a10655'; el.dispatchEvent(new Event('input')) })
    exported = await downloadFrom('save')
    assert.equal(exported.toString('ascii',0,4),'glTF')
    await writeFile(join(root,'..',prefix+'-vases.glb'),exported)
    await page.setInputFiles('#file',{name:'roundtrip.glb',mimeType:'model/gltf-binary',buffer:exported})
    await page.waitForFunction(() => document.querySelector('#imported').textContent==='roundtrip.glb')
    assert.equal(await page.inputValue('#paint'),'#a10655')
    await page.setViewportSize({width:390,height:780})
    await page.waitForTimeout(400)
    await screenshot('mobile')
    await page.goto(url + '&model=sample.glb&hdr=studio.hdr')
    await ready()
    assert.equal(await page.inputValue('#paint'),'#a10655')
    await screenshot('hdr')
    const packed=await readFile(join(__dirname,'../../graphics/scene3d/testdata/packed.glb'))
    await page.setInputFiles('#file',{name:'packed.glb',mimeType:'model/gltf-binary',buffer:packed})
    await page.waitForFunction(() => document.querySelector('#cancel').hidden)
    console.log('Compressed', await page.textContent('#status'))
    await page.waitForFunction(() => document.querySelector('#imported').textContent==='packed.glb',null,{timeout:10000})
    assert.equal(await page.textContent('#status'),'2 meshes · 2 triangles')
    // The two extension names have equal lengths. Keep the binary chunk
    // and GLB chunk lengths intact while testing the second declaration.
    const khr = Buffer.from(packed)
    const end = 20 + khr.readUInt32LE(12)
    const header = khr.toString('utf8',20,end).replaceAll('EXT_meshopt_compression','KHR_meshopt_compression')
    assert(header.includes('KHR_meshopt_compression'))
    khr.write(header,20)
    await page.setInputFiles('#file',{name:'khr.glb',mimeType:'model/gltf-binary',buffer:khr})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='khr.glb')
    assert.equal(await page.textContent('#status'),'2 meshes · 2 triangles')
    const strip=quantizedStrip()
    await page.setInputFiles('#file',{name:'strip.gltf',mimeType:'model/gltf+json',buffer:strip})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='strip.gltf')
    assert.equal(await page.textContent('#status'),'1 mesh · 2 triangles')
    const savedStrip=await downloadFrom('save')
    await writeFile(join(root,'..',prefix+'-strip.gltf'),strip)
    await writeFile(join(root,'..',prefix+'-strip.glb'),savedStrip)
    console.log('KHR Meshopt and quantized triangle strip passed')
    const wave=colorWave()
    await writeFile(join(root,'..',prefix+'-wave.gltf'),wave)
    await page.setInputFiles('#file',{name:'wave.gltf',mimeType:'model/gltf+json',buffer:wave})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='wave.gltf')
    await page.click('#play')
    await seek(0)
    const initial=await picture()
    const waveStart=await checkpoint()
    const {uv,uv1}=await page.evaluate(()=>window.trogon.pick(0,0))
    await seek(1)
    await checkDeformation(waveStart,'weights')
    const {uv:shifted,uv1:secondary}=await page.evaluate(()=>window.trogon.pickAll(0,0)[0])
    assert(Math.abs(secondary[0]-uv1[0])<.0001 && Math.abs(secondary[1]-uv1[1]-.25)<.0001)
    assert(Math.abs(shifted[0]-uv[0]-.5)<.0001 && Math.abs(shifted[1]-uv[1]+.25)<.0001)
    assert(!initial.equals(await picture()),'Color morph did not change the frame')
    const animated=await downloadFrom('save'), pose=await downloadFrom('pose')
    const readGLB=b=>JSON.parse(b.toString('utf8',20,20+b.readUInt32LE(12)))
    const attrs=readGLB(animated).meshes[0].primitives[0].targets[0]
    assert.deepEqual(Object.keys(attrs).sort(),['COLOR_0','TEXCOORD_0','TEXCOORD_1'])
    const still=readGLB(pose), prim=still.meshes[0].primitives[0]
    assert.equal(prim.targets,undefined)
    const read=(name,i)=>{
      const accessor=still.accessors[prim.attributes[name]],v=still.bufferViews[accessor.bufferView]
      return pose.readFloatLE(28+pose.readUInt32LE(12)+(v.byteOffset||0)+(accessor.byteOffset||0)+4*i)
    }
    assert(Math.abs(read('COLOR_0',0)-.02)<1e-5 && read('COLOR_0',3)===1)
    assert.equal(read('TEXCOORD_0',0),.5)
    assert.equal(read('TEXCOORD_1',1),.25)
    await writeFile(join(root,'..',prefix+'-wave.glb'),animated)
    await writeFile(join(root,'..',prefix+'-wave-pose.glb'),pose)
    await page.setInputFiles('#file',{name:'wave.glb',mimeType:'model/gltf-binary',buffer:animated})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='wave.glb')
    await page.click('#play')
    await seek(.5)
    const {uv:half,uv1:halfSecondary}=await page.evaluate(()=>window.trogon.pick(0,0))
    assert(Math.abs(halfSecondary[1]-uv1[1]-.125)<.0001)
    assert(Math.abs(half[0]-uv[0]-.25)<.0001)
    console.log('Animated primary UV, secondary UV and RGB passed')
    const avif=await readFile(join(__dirname,'../../content/assets/bake/testdata/teal.avif'))
    const avifDoc=JSON.parse(strip)
    avifDoc.extensionsRequired.push('EXT_texture_avif')
    avifDoc.extensionsUsed.push('EXT_texture_avif','KHR_materials_unlit')
    avifDoc.images=[{mimeType:'image/avif',uri:'teal.avif'}]
    avifDoc.textures=[{extensions:{EXT_texture_avif:{source:0}}}]
    avifDoc.materials=[{pbrMetallicRoughness:{baseColorTexture:{index:0}},extensions:{KHR_materials_unlit:{}}}]
    avifDoc.meshes[0].primitives[0].material=0
    await page.setInputFiles('#file',[
      {name:'avif.gltf',mimeType:'model/gltf+json',buffer:Buffer.from(JSON.stringify(avifDoc))},
      {name:'teal.avif',mimeType:'image/avif',buffer:avif}
    ])
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='avif.gltf')
    const pngModel=await downloadFrom('save')
    const jsonSize=pngModel.readUInt32LE(12)
    const pngDoc=JSON.parse(pngModel.toString('utf8',20,20+jsonSize))
    assert.equal(pngDoc.images[0].mimeType,'image/png')
    const offset=28+jsonSize+(pngDoc.bufferViews[pngDoc.images[0].bufferView].byteOffset||0)
    assert.equal(pngModel.readUInt32BE(offset+16),12)
    assert.equal(pngModel.readUInt32BE(offset+20),8)
    await writeFile(join(root,'..',prefix+'-avif.glb'),pngModel)
    avifDoc.images[0].uri='data:image/avif;base64,'+avif.toString('base64')
    const avifInline=Buffer.from(JSON.stringify(avifDoc))
    await writeFile(join(root,'..',prefix+'-avif.gltf'),avifInline)
    await page.setViewportSize({width:1080,height:720})
    const fixture=path=>readFile(join(__dirname,'../../graphics/scene3d/testdata',path))
    const panel=await fixture('panel.fbx'), glaze=await fixture('maps/glaze tile.png')
    const koi=await fixture('koi.fbx')
    const fbxFile=(name,buffer)=>({name,mimeType:'application/octet-stream',buffer})
    const choose=async(name,buffer,extra=[])=>{
      const start=Date.now()
      await page.setInputFiles('#file',[fbxFile(name,buffer),...extra])
      await page.waitForFunction(()=>document.querySelector('#cancel').hidden,null,{timeout:frameTimeout})
      assert.equal(await page.textContent('#imported'),name,await page.textContent('#status'))
      if(name==='orrery.usda')console.log('Orrery USDA selection to ready',Date.now()-start,'ms')
    }
    const checkPanel=async()=>{
      assert.equal(await page.textContent('#status'),'2 meshes · 4 triangles')
      const doc=readGLB(Buffer.from(await page.evaluate(()=>Array.from(window.trogon.export()))))
      assert.equal(doc.images.length,1)
      assert(doc.meshes.every(m=>m.primitives[0].attributes.COLOR_0!=null))
    }
    await choose('panel.FBX',panel,[fbxFile('glaze tile.png',glaze)])
    await checkPanel()
    bundle.set('assets/panel.fbx',panel)
    bundle.set('assets/maps/glaze%20tile.png',glaze)
    await page.evaluate(()=>window.trogon.load('assets/panel.fbx?revision=1'))
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    assert.equal(await page.textContent('#imported'),'Imported model',await page.textContent('#status'))
    await checkPanel()
    await choose('koi.fbx',koi)
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Reef'])
    assert.equal(await page.locator('#clip option').first().textContent(),'Swim')
    await page.click('#play')
    await page.selectOption('#camera',{label:'Reef'})
    await seek(0)
    const startPose=await picture()
    await seek(1.25)
    assert(!startPose.equals(await picture()),'FBX animation must change the image')
    assert(await page.evaluate(()=>window.trogon.pick(0,0)))
    await screenshot('koi')
    const fish=await downloadFrom('save'), fishDoc=readGLB(fish)
    assert.equal(fishDoc.animations[0].name,'Swim')
    assert.equal(fishDoc.animations[0].channels.filter(c=>c.target.path==='weights').length,2)
    assert(fishDoc.skins.length>0 && fishDoc.skins.every(s=>s.joints.length===2))
    assert.equal(fishDoc.images[0].mimeType,'image/png')
    assert.equal(fishDoc.cameras.length,1)
    await writeFile(join(root,'..',prefix+'-koi.glb'),fish)
    await choose('koi.glb',fish)
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Reef'])
    console.log('FBX animation, GLB round trip, ASCII sidecar and URL passed')
    const orbits=await fixture('orrery.usdz')
    const usdLayer=await fixture('orrery.usda')
    const usdBinary=await fixture('orrery.usdc')
    const tile=fbxFile('glaze tile.png',glaze)
    const rootLayer=Buffer.from('#usda 1.0\ndef Xform "System" ( references = @parts/body.usdc@ ) {}')
    await page.setInputFiles('#file',[fbxFile('body.usdc',usdBinary),fbxFile('system.usda',rootLayer),tile])
    await page.selectOption('#usdRoot','system.usda')
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    assert.equal(await page.textContent('#imported'),'system.usda',await page.textContent('#status'))
    assert.equal(await page.textContent('#status'),'14 meshes · 7808 triangles')
    assert(await page.locator('#usdPanel').isHidden())
    console.log('Multi-file USD references passed')
    await choose('orrery.usda',usdLayer,[tile])
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait'])
    await choose('orrery.usdc',usdBinary,[tile])
    assert.equal(await page.textContent('#status'),'14 meshes · 7808 triangles')
    bundle.set('assets/orrery.usd',usdBinary)
    await page.evaluate(()=>window.trogon.load('assets/orrery.usd?rev=2'))
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    assert.equal(await page.textContent('#imported'),'Imported model',await page.textContent('#status'))
    await choose('orrery.usdz',orbits)
    assert.equal(await page.locator('#clip option').first().textContent(),'Timeline')
    await page.click('#play')
    await page.selectOption('#camera',{label:'Portrait'})
    await seek(0)
    const zero=await picture()
    await seek(1)
    assert(!zero.equals(await picture()),'USD orbit is static')
    await screenshot('orrery')
    const orbitGLB=await downloadFrom('save')
    const orbitDoc=readGLB(orbitGLB)
    assert.equal(orbitDoc.animations.length,1)
    assert.equal(orbitDoc.images.length,1)
    await page.locator('#exports summary').click()
    const orbitUSDZ=await downloadFrom('usdz'), orbitUSDA=await downloadFrom('usda')
    assert.equal(orbitUSDZ.readUInt32LE(),0x04034b50)
    assert.match(orbitUSDA.subarray(0,16).toString(),/^#usda 1.0/)
    await page.locator('#exports summary').click()
    for(const [ext,buffer] of [['usdz',orbitUSDZ],['usda',orbitUSDA],['glb',orbitGLB]]){
      const name='orbit.'+ext
      await writeFile(join(root,'..',prefix+'-'+name),buffer)
      await choose(name,buffer)
      assert.equal(await page.textContent('#status'),'14 meshes · 7808 triangles')
      assert.equal(await page.locator('#motion').isVisible(),ext==='glb')
    }
    console.log('USD text, crate, package, timeline and exports passed')
    await choose('bloom.usdz',await fixture('bloom.usdz'))
    const showBloom=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Front'})
      await seek(0)
      const closed=await picture()
      await seek(1)
      assert(!closed.equals(await picture()),'PointInstancer is static')
      const stats=await page.evaluate(()=>window.trogon.stats())
      assert.equal(stats.Instances,190)
      assert.equal(stats.Triangles,3040)
      if (activeRenderer==='webgl') assert(stats.Draws-stats.ShadowDraws<=13)
      console.log('PointInstancer',stats.Instances,'instances',activeRenderer==='webgl' ? stats.Draws+' draws' : 'submitted')
    }
    await showBloom()
    await screenshot('bloom')
    const bloom=await downloadFrom('save')
    const bloomDoc=readGLB(bloom)
    assert.equal(bloomDoc.nodes.filter(n=>n.name==='Visibility'&&n.scale?.every(x=>x===0)).length,28)
    assert.equal(bloomDoc.materials.length,10)
    assert.equal(bloomDoc.meshes.length,13)
    assert(bloomDoc.animations[0].samplers.some(s=>s.interpolation==='STEP'))
    await writeFile(join(root,'..',prefix+'-bloom.glb'),bloom)
    await choose('bloom.glb',bloom)
    await showBloom()
    console.log('Animated PointInstancer and GLB round trip passed')
    await choose('flight.usdz',await fixture('flight.usdz'))
    const showFlight=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Portrait'})
      await seek(.5)
      const spread=await picture()
      const start=await checkpoint()
      await seek(1.25)
      assert(!spread.equals(await picture()),'Wing pose did not change')
      await checkDeformation(start,'palettes')
      await checkDeformation(start,'weights')
    }
    await showFlight()
    await screenshot('flight')
    const flight=await downloadFrom('save'), flightPose=await downloadFrom('pose')
    const flightDoc=readGLB(flight)
    assert.equal(flightDoc.skins.length,3)
    assert(flightDoc.skins.every(s=>s.joints.length===8))
    assert.equal(flightDoc.animations[0].channels.filter(c=>c.target.path==='weights').length,1)
    assert(!readGLB(flightPose).skins && !readGLB(flightPose).animations)
    await writeFile(join(root,'..',prefix+'-flight.glb'),flight)
    await writeFile(join(root,'..',prefix+'-flight-pose.glb'),flightPose)
    await choose('flight.glb',flight)
    await showFlight()
    console.log('UsdSkel joints, blend shapes, pose and animated GLB passed')
    const showRay=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Glide'})
      await seek(.5)
      const high=await picture()
      const before=await checkpoint()
      // The last two positions need samples beyond the 16th GPU slot.
      await seek(1.65)
      const low=await picture()
      await seek(1.625)
      const last=await picture()
      assert(!high.equals(low) && !last.equals(low),'Late point samples are frozen')
      await checkDeformation(before,'weights')
    }
    await choose('ray.usdz',await fixture('ray.usdz'))
    assert.equal(await page.textContent('#status'),'3 meshes · 5324 triangles')
    await showRay()
    await screenshot('ray')
    const ray=await downloadFrom('save'),rayPose=await downloadFrom('pose')
    const rayDoc=readGLB(ray)
    assert.equal(rayDoc.animations[0].channels.filter(c=>c.target.path==='weights').length,3)
    assert(rayDoc.meshes.every(m=>m.primitives[0].targets.length===32))
    assert(!readGLB(rayPose).animations && readGLB(rayPose).meshes.every(m=>!m.primitives[0].targets))
    await writeFile(join(root,'..',prefix+'-ray.glb'),ray)
    await writeFile(join(root,'..',prefix+'-ray-pose.glb'),rayPose)
    await choose('ray.glb',ray)
    await showRay()
    console.log('USD vertex cache, late samples and GLB round trip passed')
    const twist=async channel=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Twist'})
      await seek(0)
      const open=await picture()
      const before=await checkpoint()
      await seek(1)
      assert(!open.equals(await picture()),'Lanterns did not twist')
      await checkDeformation(before,channel)
    }
    await choose('lanterns.usdz',await fixture('lanterns.usdz'))
    assert.equal(await page.textContent('#status'),'2 meshes · 18944 triangles')
    await twist('palettes')
    await screenshot('lanterns')
    const lanterns=await downloadFrom('save'), lanternPose=await downloadFrom('pose')
    const lanternDoc=readGLB(lanterns)
    assert.equal(lanternDoc.skins.length,1)
    assert.equal(lanternDoc.animations[0].channels.filter(c=>c.target.path==='weights').length,1)
    assert.equal(lanternDoc.meshes.filter(m=>m.primitives[0].targets?.length===96).length,1)
    assert(!readGLB(lanternPose).skins && !readGLB(lanternPose).animations)
    await writeFile(join(root,'..',prefix+'-lanterns.glb'),lanterns)
    await writeFile(join(root,'..',prefix+'-lanterns-pose.glb'),lanternPose)
    await choose('lanterns.glb',lanterns)
    await twist('weights')
    console.log('Dual quaternion twist, linear control and animated GLB passed')
    const showKettle=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Studio'})
      await seek(0)
      const closed=await picture()
      const before=await checkpoint()
      await seek(1)
      assert(!closed.equals(await picture()),'Subdivided lid did not move')
      await checkDeformation(before,'weights')
    }
    await choose('kettle.usdz',await fixture('kettle.usdz'))
    assert.equal(await page.textContent('#status'),'3 meshes · 46208 triangles')
    await showKettle()
    await screenshot('kettle')
    const kettle=await downloadFrom('save'),kettlePose=await downloadFrom('pose')
    const pot=readGLB(kettle)
    assert.equal(pot.animations[0].channels.filter(c=>c.target.path==='weights').length,3)
    assert(pot.meshes.every(m=>m.primitives[0].targets.length===12))
    assert(!readGLB(kettlePose).animations && readGLB(kettlePose).meshes.every(m=>!m.primitives[0].targets))
    await writeFile(join(root,'..',prefix+'-kettle.glb'),kettle)
    await writeFile(join(root,'..',prefix+'-kettle-pose.glb'),kettlePose)
    await choose('kettle.glb',kettle)
    await showKettle()
    console.log('Catmull-Clark, Loop subdivision and animated GLB passed')
    const showPinwheels=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'GardenView'})
      await seek(0)
      const start=await picture()
      await seek(1)
      assert(!start.equals(await picture()),'Layered pinwheels did not move')
    }
    await choose('pinwheels.usdz',await fixture('pinwheels.usdz'))
    assert.equal(await page.textContent('#status'),'9 meshes · 19992 triangles')
    await showPinwheels()
    await screenshot('pinwheels')
    const wheels=await downloadFrom('save'),wheelsPose=await downloadFrom('pose')
    const garden=readGLB(wheels)
    assert.equal(garden.animations[0].channels.filter(c=>c.target.path==='rotation').length,3)
    assert(!readGLB(wheelsPose).animations)
    for (const rgb of [[.008,.82,.64],[1,.048,.008],[.021,.26,1]]) {
      assert(garden.materials.some(m=>rgb.every((v,i)=>Math.abs(m.pbrMetallicRoughness?.baseColorFactor?.[i]-v)<.00001)),'Lost enamel variant '+rgb)
    }
    await writeFile(join(root,'..',prefix+'-pinwheels.glb'),wheels)
    await writeFile(join(root,'..',prefix+'-pinwheels-pose.glb'),wheelsPose)
    await choose('pinwheels.glb',wheels)
    await showPinwheels()
    console.log('USD layers, payload, references, enamel variants and animated GLB passed')
    const showOctopus=async()=>{
      await page.click('#play')
      await page.selectOption('#camera',{label:'Portrait'})
      await seek(0)
      const rest=await picture()
      const before=await checkpoint()
      await seek(1.5)
      const glide=await picture()
      await seek(1)
      assert(!rest.equals(glide) && !glide.equals(await picture()),'Clip playback did not cross the file switch')
      await checkDeformation(before,'weights')
    }
    await choose('octopus.usdz',await fixture('octopus.usdz'))
    assert.equal(await page.textContent('#status'),'3 meshes · 27296 triangles')
    await showOctopus()
    await screenshot('octopus')
    const swim=await downloadFrom('save'),swimPose=await downloadFrom('pose')
    const octopus=readGLB(swim)
    const motion=octopus.animations[0].channels
    assert.equal(motion.filter(c=>c.target.path==='translation').length,1)
    assert.equal(motion.filter(c=>c.target.path==='weights').length,1)
    assert.equal(octopus.meshes.filter(m=>m.primitives[0].targets?.length===18).length,1)
    assert(!readGLB(swimPose).animations && readGLB(swimPose).meshes.every(m=>!m.primitives[0].targets))
    await writeFile(join(root,'..',prefix+'-octopus.glb'),swim)
    await writeFile(join(root,'..',prefix+'-octopus-pose.glb'),swimPose)
    await choose('octopus.glb',swim)
    await showOctopus()
    console.log('USD value clips, numbered files, retiming and GLB playback passed')
    const showFerris=async()=>{
      assert.equal(await page.textContent('#status'),'18 meshes · 33952 triangles')
      await page.click('#play')
      await page.selectOption('#camera',{label:'Boardwalk'})
      await seek(0)
      const rest=await picture()
      await seek(1)
      assert(!rest.equals(await picture()),'The Ferris wheel did not turn')
    }
    const assignments=JSON.parse(await fixture('ferris.json'))
    const checkPaint=(gltf,purpose)=>{
      const colors=[]
      const visit=i=>{
        const node=gltf.nodes[i]
        if(node.mesh!=null)for(const p of gltf.meshes[node.mesh].primitives){
          colors.push(gltf.materials[p.material].pbrMetallicRoughness.baseColorFactor||[1,1,1,1])
        }
        node.children?.forEach(visit)
      }
      gltf.scenes[gltf.scene||0].nodes.forEach(visit)
      assert.equal(colors.length,18)
      assignments[purpose].forEach(({path,color},i)=>assert(color.every((x,c)=>Math.abs(colors[i][c]-x)<1e-5),purpose+' '+path))
    }
    const wheelFile=await fixture('ferris.usdz')
    await choose('ferris.usdz',wheelFile)
    await showFerris()
    await screenshot('ferris')
    const ride=await downloadFrom('save'),ridePose=await downloadFrom('pose')
    assert.equal(readGLB(ride).animations[0].channels.filter(c=>c.target.path==='rotation').length,9)
    assert(!readGLB(ridePose).animations)
    checkPaint(readGLB(ride),'all')
    checkPaint(readGLB(ridePose),'all')
    await writeFile(join(root,'..',prefix+'-ferris.glb'),ride)
    await writeFile(join(root,'..',prefix+'-ferris-pose.glb'),ridePose)
    await page.selectOption('#speed','.5')
    for(const purpose of ['preview','full','']){
      await page.selectOption('#usdPurpose',purpose)
      await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
      assert.equal(await page.inputValue('#usdPurpose'),purpose,await page.textContent('#status'))
      assert.equal(await page.textContent('#camera option:checked'),'Boardwalk')
      assert.equal(await page.inputValue('#seek'),'1')
      assert.equal(await page.textContent('#play'),'Play')
      assert.equal(await page.inputValue('#speed'),'.5')
      checkPaint(readGLB(await downloadFrom('save')),purpose||'all')
    }
    bundle.set('assets/ferris.usdz',wheelFile)
    await page.evaluate(()=>window.trogon.load('assets/ferris.usdz',{materialPurpose:'preview'}))
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    assert.equal(await page.inputValue('#usdPurpose'),'preview',await page.textContent('#status'))
    checkPaint(readGLB(await downloadFrom('save')),'preview')
    await choose('ferris.glb',ride)
    assert(await page.isHidden('#purposePanel'))
    await showFerris()
    console.log('USD collection bindings, material purposes and animated GLB passed')
    const active = await page.getAttribute('body','data-renderer')
    await page.goto(require('node:url').pathToFileURL(join(root,'Trogon-Viewer.html')).href)
    await ready()
    assert.equal(await page.getAttribute('body','data-renderer'),'webgl')
    assert.equal(await page.locator('#study optgroup option').count(),112)
    await page.setInputFiles('#file',{name:'inline.gltf',mimeType:'model/gltf+json',buffer:avifInline})
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='inline.gltf')
    assert.equal(await page.evaluate(()=>window.trogon.export('glb').byteLength),pngModel.length)
    console.log('AVIF sidecar, PNG export and offline data URI passed')
    await choose('offline.fbx',koi)
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Reef'])
    assert.equal(await page.locator('#clip option').first().textContent(),'Swim')
    console.log('Offline FBX passed')
    await choose('offline.usdz',orbits)
    assert.deepEqual(await page.evaluate(()=>window.trogon.cameras()),['Portrait'])
    console.log('Offline USDZ passed')
    assert.deepEqual(errors,[])
    if(engine==='chromium'){
      const mobile=await browser.newPage({isMobile:true,hasTouch:true,viewport:{width:390,height:780}})
      await mobile.goto(url.split('?')[0])
      await mobile.waitForFunction(()=>window.trogon?.stats().Frames>0)
      await mobile.evaluate(()=>window.trogon.render({meshes:[{kind:'box',name:'Tap target'}]}))
      await mobile.locator('canvas').tap()
      assert.equal(await mobile.textContent('#selection'),'Tap target')
      await mobile.close()
    }
    console.log(prefix, 'passed with', active, 'and offline viewer passed')
  } finally {
    if (browser) await browser.close()
    server.close()
  }
}
run().catch(err => { console.error(err);process.exitCode=1 })
