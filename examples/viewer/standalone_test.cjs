// Run with a build directory and optionally a Playwright browser name.
const assert=require('node:assert/strict')
const {execFileSync}=require('node:child_process')
const {mkdtempSync,writeFileSync,rmSync}=require('node:fs')
const {join,resolve}=require('node:path')
const {tmpdir}=require('node:os')
const {pathToFileURL}=require('node:url')
const {chromium,firefox,webkit}=require('playwright')

async function test(dir,browserName){
  const engine={chromium,firefox,webkit}[browserName]
  const options=engine===chromium?{args:['--enable-unsafe-swiftshader','--use-angle=swiftshader']}:{}
  if(process.env.VIEWER_BROWSER)options.executablePath=process.env.VIEWER_BROWSER
  const browser=await engine.launch(options)
  const scratch=mkdtempSync(join(tmpdir(),'trogon-standalone-'))
  try{
    const data=join(__dirname,'../../graphics/scene3d/testdata')
    const model=(name,...files)=>{
      const output=join(scratch,name+'.html')
      execFileSync(process.execPath,[join(__dirname,'standalone.cjs'),dir,output,...files],{stdio:'pipe'})
      return pathToFileURL(output).href
    }
    const bird=join(data,'flight.usdz')
    const flight=model('Flight',bird,'--camera=1')
    assert.throws(()=>model('Flight',bird),/EEXIST/)
    assert.throws(()=>model('Two',bird,join(data,'vessel.obj')),/one model/)
    assert.throws(()=>model('Duplicate',bird,bird),/Duplicate filename/)
    const vase=model('Vase',join(data,'vessel.obj'),join(data,'vessel.mtl'),join(data,'maps/glaze tile.png'))
    const layer=join(scratch,'system.usda')
    writeFileSync(layer,'#usda 1.0\ndef Xform "System" (references=@orrery.usdc@) {}')
    const system=model('System',layer,join(data,'orrery.usdc'),join(data,'maps/glaze tile.png'))
    const page=await browser.newPage({viewport:{width:1080,height:720}})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    await page.route(/^https?:/,route=>{
      errors.push(route.request().url())
      return route.abort()
    })
    // WebKit's offline emulation also blocks file URLs.
    if(engine!==webkit)await page.context().setOffline(true)
    async function check(url,name,meshes,triangles){
      await page.goto(url)
      await page.waitForFunction(n=>document.querySelector('#imported').textContent===n,name)
      assert.equal(await page.textContent('#status'),meshes+' meshes · '+triangles+' triangles')
      const doc=await page.evaluate(()=>{
        const bytes=window.trogon.export('glb')
        const size=new DataView(bytes.buffer,bytes.byteOffset).getUint32(12,true)
        return JSON.parse(new TextDecoder().decode(bytes.subarray(20,20+size)))
      })
      assert.deepEqual(errors,[])
      return doc
    }
    const doc=await check(flight,'flight.usdz',3,6076)
    assert.equal(await page.textContent('#camera option:checked'),'Portrait')
    assert.equal(doc.skins.length,3)
    assert.equal(doc.animations.length,1)
    const canvas=page.locator('canvas')
    const frame=await canvas.screenshot()
    await page.waitForTimeout(425)
    assert(!frame.equals(await canvas.screenshot()))
    assert.equal((await check(vase,'vessel.obj',7,4464)).images.length,3)
    assert.equal((await check(system,'system.usda',14,7808)).images.length,1)
    assert.throws(()=>model('Missing','--study=Unknown study'),/Unknown study/)
    const opal=model('Opal','--study=Opal')
    await check(opal,'Opal',6,4848)
    await page.waitForFunction(()=>window.trogon.shaderTime().seconds>0)
    const snapshot=await page.evaluate(()=>{
      window.trogon.shaderTime(3.25)
      window.trogon.uniform(1,[.5,.0078125,.9375,1])
      return new TextDecoder().decode(window.trogon.export('scene'))
    })
    const path=join(scratch,'Color.scene')
    writeFileSync(path,snapshot)
    await check(model('Color',path),'Opal',6,4848)
    assert.deepEqual(await page.evaluate(()=>window.trogon.shaderTime()),{seconds:3.25,paused:true})
    assert.deepEqual(await page.evaluate(()=>window.trogon.uniform(1)),[.5,.0078125,.9375,1])
    assert.equal(await page.evaluate(()=>new TextDecoder().decode(window.trogon.export('scene'))),snapshot)
    assert.deepEqual(errors,[])
    console.log(browserName,'Opal and saved study preserved the graph, uniform and clock')
    // Put the graph only on an alternate material. The initial display
    // must retain its inputs until the user switches to the live variant.
    const enamel=await page.evaluate(()=>JSON.parse(new TextDecoder().decode(trogon.export('gltf'))))
    const ext='KHR_materials_variants'
    enamel.extensionsUsed=[...(enamel.extensionsUsed||[]),ext]
    enamel.extensions={...enamel.extensions,[ext]:{variants:[{name:'Enamel'}]}}
    const live=enamel.materials.findIndex(m=>m.extras?.trogon?.graph)
    assert(live>=0)
    const prim=enamel.meshes.flatMap(m=>m.primitives).find(p=>p.material===live)
    prim.extensions={...prim.extensions,[ext]:{mappings:[{material:live,variants:[0]}]}}
    prim.material=enamel.materials.push({pbrMetallicRoughness:{baseColorFactor:[.5,.5,.5,1]}})-1
    const alt=join(scratch,'Variant.gltf')
    writeFileSync(alt,JSON.stringify(enamel))
    const reexport=await check(model('Variant',alt),'Variant.gltf',6,4848)
    assert.equal(await page.isHidden('#shaderPanel'),true)
    assert.deepEqual(reexport.scenes[0].extras.trogon.shaderInputs,enamel.scenes[0].extras.trogon.shaderInputs)
    assert.deepEqual(reexport.materials.find(m=>m.extras?.trogon?.graph).extras,enamel.materials[live].extras)
    await page.evaluate(()=>trogon.variant(1))
    assert.equal(await page.isVisible('#shaderPanel'),true)
    assert.equal(await page.locator('#shaderSlot option').count(),4)
    assert.deepEqual(await page.evaluate(()=>trogon.uniform(1)),[.5,.0078125,.9375,1])
    assert.deepEqual(await page.evaluate(()=>trogon.shaderTime()),{seconds:3.25,paused:true})
    await page.evaluate(()=>trogon.variant(0))
    assert.equal(await page.isHidden('#shaderPanel'),true)
    console.log(browserName,'inactive glTF variant retained shader inputs and graph through GLB export')
    const globe=await check(model('Solstice','--study=Solstice'),'Solstice',6,4848)
    assert.equal(globe.images.length,1)
    assert(globe.materials.some(m=>m.pbrMetallicRoughness?.baseColorTexture))
    await page.waitForFunction(()=>document.querySelector('#textureInfo').textContent==='512 × 256')
    await page.evaluate(()=>trogon.shaderTime(2.5))
    await page.locator('#playground summary').click()
    await page.click('#editGraph')
    assert.equal(await page.locator('#graphMesh option').count(),6)
    assert.equal(await page.locator('#steps .block').count(),31)
    const scene=()=>page.evaluate(()=>JSON.parse(new TextDecoder().decode(trogon.export('scene'))))
    const before=await scene()
    const material=before.meshes[0].graph
    const sample=material.nodes.findIndex(n=>n.op==='sample')
    const uv=material.nodes.findIndex(n=>n.op==='uv')+1
    assert(uv>0&&sample>=uv)
    const select=page.locator('#steps .block').nth(sample).locator('select')
    assert.equal(await select.nth(1).inputValue(),'17')
    await select.nth(2).selectOption(String(uv))
    const after=await scene()
    assert.equal(after.meshes[0].graph.nodes[sample].inputs[0],uv)
    assert.deepEqual(after.meshes.slice(1),before.meshes.slice(1))
    assert.deepEqual(after.textures,before.textures)
    assert.deepEqual(after.meshes[0].graph.outputs,material.outputs)
    assert.equal(after.shaderTime,2.5)
    assert.equal(after.shaderPaused,true)
    const edited=join(scratch,'Scenery.scene')
    writeFileSync(edited,JSON.stringify(after))
    await check(model('Scenery',edited),'Solstice',6,4848)
    assert.deepEqual((await scene()).textures,after.textures)
    assert.deepEqual((await scene()).meshes[0].graph,after.meshes[0].graph)
    await page.setInputFiles('#newTextureFile',join(data,'maps/glaze tile.png'))
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='glaze tile.png')
    const tile=await scene()
    assert(tile.textures[0].src.startsWith('data:image/png;base64,'))
    assert.equal(tile.meshes.length,1)
    assert.equal(tile.meshes[0].graph.nodes[1].op,'sample')
    assert.deepEqual(errors,[])
    console.log(browserName,'Solstice rewired UVs, retained all six meshes and loaded an image offline')
    console.log(browserName,'standalone USDZ, OBJ with maps and referenced USD layer passed without HTTP requests')
  }finally{
    await browser.close()
    rmSync(scratch,{recursive:true,force:true})
  }
}

test(resolve(process.argv[2]),process.argv[3]||'chromium').catch(e=>{console.error(e);process.exitCode=1})
