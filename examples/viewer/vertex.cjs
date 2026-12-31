// Run via smoke.cjs <build-dir> <browser> <renderer> vertices.
const {writeFile}=require('node:fs/promises')
const {join}=require('node:path')
const assert=require('node:assert/strict')
const {frameError}=require('./texture.cjs')

module.exports=async function vertices(page,root,prefix,renderer,timeout,screenshot,download){
  const gpu=renderer==='webgpu'
  if(gpu){
    const values=await page.evaluate(async()=>{
      const program=await trogon.createCompute(`
        @group(0) @binding(0) var<storage,read> src:array<u32>;
        @group(0) @binding(1) var<storage,read_write> dst:array<u32>;
        @compute @workgroup_size(4)
        fn main(@builtin(global_invocation_id) id:vec3<u32>){
          dst[id.x]=src[id.x]*3u+id.x;
        }`,[{size:32,readOnly:true},{size:32}])
      try{
        program.write(0,new Uint32Array([1,2,3,4,5,6,7,8]))
        program.dispatch(2)
        const a=await program.read(1)
        program.write(0,new Uint32Array([100]),4)
        program.dispatch(2)
        return [...new Uint32Array(a),...new Uint32Array(await program.read(1,4,4))]
      }finally{program.close()}
    })
    assert.deepEqual(values,[3,7,11,15,19,23,27,31,301])
    console.log('WebGPU compute and partial readback passed')
  }
  const crop=()=>page.screenshot({clip:{x:290,y:244,width:280,height:208},timeout})
  const counters=()=>page.evaluate(()=>({...globalThis.deformCalls,compiles:globalThis.shaderCompiles}))
  const glb=bytes=>JSON.parse(bytes.subarray(20,20+bytes.readUInt32LE(12)))
  const save=(name,bytes)=>writeFile(join(root,'..',prefix+'-'+name+'.glb'),bytes)
  const frame=async seconds=>{
    const prior=await page.evaluate(t=>{const f=trogon.stats().Frames;trogon.shaderTime(t);return f},seconds)
    await page.waitForFunction(f=>trogon.stats().Frames>f,prior,{timeout})
    await page.waitForTimeout(gpu?470:220)
    return crop()
  }
  await page.selectOption('#study',{label:'Trade winds'})
  await page.waitForFunction(()=>trogon.shaderTime().seconds>0,null,{timeout})
  assert.equal(await page.locator('#shaderSlot option').count(),1)
  assert.equal(await page.inputValue('#shaderY'),'3.2')
  await page.locator('aside').evaluate(el=>el.scrollTop=0)
  await page.waitForTimeout(gpu?2600:680)
  const first=await frame(.375)
  const start=await counters()
  const movement=await frameError(page,first,await frame(1.25))
  assert(movement>.02,'Flag did not move '+movement)
  const end=await counters()
  assert.equal(end.compiles,start.compiles)
  if(!gpu){
    assert.equal(end.buffers,start.buffers)
    assert(end.weights>start.weights)
  }
  await page.evaluate(()=>trogon.uniform(0,[.75,3.25,0,0]))
  const changed=await frame(.375)
  assert(await frameError(page,first,changed)>.004)
  await screenshot('wind')
  const model=await download('save')
  const doc=glb(model)
  const prim=doc.meshes[0].primitives[0]
  assert.equal(prim.targets.length,5)
  assert.equal(prim.extras.trogon.vertexGraph.targets.length,5)
  assert(prim.targets.every(t=>['POSITION','NORMAL','TANGENT'].every(k=>k in t)))
  assert.deepEqual(doc.scenes[0].extras.trogon.shaderInputs,{time:.375,paused:true,uniforms:[[.75,3.25,0,0]]})
  await save('wind',model)
  const pose=await download('pose')
  assert(!glb(pose).meshes.some(m=>m.primitives.some(p=>p.targets || p.extras?.trogon?.vertexGraph)))
  await save('wind-pose',pose)
  const study=JSON.parse(await download('saveStudy'))
  assert.equal(study.meshes[0].vertexGraph.targets.length,5)
  assert.deepEqual(study.uniforms[0],[.75,3.25,0,0])
  await page.selectOption('#scene','radio')
  await page.setInputFiles('#file',{name:'Flag.glb',mimeType:'model/gltf-binary',buffer:model})
  await page.waitForFunction(()=>document.querySelector('#imported').textContent==='Flag.glb',null,{timeout})
  assert.deepEqual(await page.evaluate(()=>trogon.shaderTime()),{seconds:.375,paused:true})
  assert.deepEqual(await page.evaluate(()=>trogon.uniform(0)),[.75,3.25,0,0])
  await page.waitForTimeout(gpu?1300:440)
  const before=await crop()
  const reloaded=await frameError(page,before,await frame(2))
  assert(reloaded>.02,'Graph did not animate after GLB reload '+reloaded)
  console.log('Vertex graph animation and GLB reload passed',JSON.stringify({movement,reloaded,compiles:end.compiles-start.compiles,weightUpdates:gpu?null:end.weights-start.weights,bufferUpdates:gpu?null:end.buffers-start.buffers}))
  for(const [name,file] of [['Sea anemone','anemone'],['Wave loom','loom']]){
    await page.selectOption('#study',{label:name})
    await page.waitForFunction(()=>trogon.shaderTime().seconds>0,null,{timeout})
    await page.locator('aside').evaluate(el=>el.scrollTop=0)
    await page.waitForTimeout(gpu?2500:550)
    const a=await frame(1)
    await screenshot(file)
    const active=await counters()
    const delta=await frameError(page,a,await frame(2.125))
    assert(delta>.01,name+' unchanged '+delta)
    const done=await counters()
    if(!gpu){
      assert.equal(done.buffers,active.buffers)
      assert(done.weights>active.weights)
    }
    assert.equal(done.compiles,active.compiles)
    console.log(name,'motion RMS',delta,await page.textContent('#status'))
  }
  for(const [name,file] of [['Tidal lens','tidal'],['Pulse garden','garden']]){
    await page.selectOption('#study',{label:name})
    await page.waitForFunction(()=>trogon.shaderTime().seconds>0,null,{timeout})
    await page.locator('aside').evaluate(el=>el.scrollTop=0)
    await page.waitForTimeout(gpu?2800:650)
    const a=await frame(.45)
    await screenshot(file)
    const start=await counters()
    const delta=await frameError(page,a,await frame(1.38))
    assert(delta>.005,name+' unchanged '+delta)
    const end=await counters()
    if(!gpu)assert.equal(end.buffers,start.buffers)
    assert.equal(end.compiles,start.compiles)
    if(file==='tidal'){
      await page.evaluate(()=>trogon.uniform(0,[7,1.5707963,1,0]))
      const edit=await frameError(page,a,await frame(.45))
      assert(edit>.005,'Frequency edit did not change waves')
      const baked=await download('motionGLB')
      const motion=glb(baked)
      assert.equal(motion.animations[0].channels[0].target.path,'weights')
      assert.equal(motion.meshes[0].primitives[0].targets.length,96)
      assert(!motion.meshes[0].primitives[0].extras?.trogon?.vertexGraph)
      await save('tidal-motion',baked)
    }
    console.log(name,'motion RMS',delta,await page.textContent('#status'))
  }
  await page.selectOption('#study',{label:'Greetings'})
  await page.waitForFunction(()=>trogon.stats().Triangles>10000 && document.querySelector('#selection').textContent==='Olá',null,{timeout})
  await page.waitForTimeout(gpu?1200:400)
  await screenshot('greetings')
  await page.selectOption('#scene','robot')
  await page.waitForFunction(()=>document.querySelectorAll('#overlayClip option').length===2,null,{timeout})
  await page.evaluate(()=>trogon.layer(1,.5,true))
  assert.equal(await page.inputValue('#overlayWeight'),'0.5')
  assert(await page.isChecked('#overlayAdd'))
  await page.evaluate(()=>trogon.layer(1,0))
  assert.equal(await page.inputValue('#overlayWeight'),'0')
  const invalid=await page.evaluate(()=>{
    const v=trogon.vertexGraph
    let count=0
    for(const build of [
      g=>[{offset:g.multiply(g.uv(),g.time()),weight:1}],
      g=>[{offset:g.normal(),weight:g.uv()}],
      g=>[{offset:g.uv(),weight:1}],
      g=>Array(17).fill({offset:g.normal(),weight:1})
    ])try{trogon.render({meshes:[{kind:'box',vertexGraph:v(build)}]})}catch{count++}
    return count
  })
  assert.equal(invalid,4)
  console.log('Vertex graph validation passed')
}
