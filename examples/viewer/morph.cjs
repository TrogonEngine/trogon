// node examples/viewer/morph.cjs <web build> [webgl|webgpu] [skin|cache]
// Compare animated texture coordinates, signed weights and RGBA at one
// second to a static mesh evaluated directly from the source arrays.
const { chromium } = require('playwright')
const { join } = require('node:path')
const { writeFile, readFile } = require('node:fs/promises')
const assert = require('node:assert/strict')
const cols = 256, rows = 64, count = cols*rows

function silk(image, set, baked, mode, skin) {
  const doc = {
    asset:{version:'2.0',generator:'Trogon silk study'},
    scene:0, scenes:[{nodes:[0,1]}],
    nodes:[{name:'Silk',mesh:0},{name:'Front',camera:0,translation:[0,0,5]}],
    cameras:[{type:'orthographic',orthographic:{xmag:2.65,ymag:2.12,znear:.1,zfar:10}}],
    extensionsUsed:['KHR_materials_unlit'],
    materials:[{doubleSided:true,alphaMode:'MASK',alphaCutoff:.5,
      extensions:{KHR_materials_unlit:{}},pbrMetallicRoughness:{baseColorTexture:{index:0,texCoord:set}}}],
    images:[{uri:image}],textures:[{source:0}],
    accessors:[],bufferViews:[]
  }
  const data = []
  let size = 0
  function add(type,numbers,meta={}) {
    const index = numbers instanceof Uint32Array
    const joints=numbers instanceof Uint8Array
    const bytes=Buffer.from(index || joints ? numbers.buffer : new Float32Array(numbers).buffer)
    const bufferView = doc.bufferViews.push({buffer:0,byteOffset:size,byteLength:bytes.length})-1
    size += bytes.length
    data.push(bytes)
    return doc.accessors.push({bufferView,type,count:numbers.length/(Number(type.at(-1))||1),
      componentType:joints?5121:index?5125:5126,...meta})-1
  }
  const base = {POSITION:[],TEXCOORD_0:[],TEXCOORD_1:[],COLOR_0:[]}
  const change = {POSITION:[],TEXCOORD_0:[],TEXCOORD_1:[],COLOR_0:[]}
  const accent = {COLOR_0:[]}
  const indices = []
  const joints=[], weights=[]
  const shifts=[[.34,.08,.11],[-.27,.31,-.1],[-.36,-.27,.03],[.18,-.35,-.12]]
  const {PI,sin,cos,pow} = Math
  for (let y=0;y<rows;y++) for (let x=0;x<cols;x++) {
    const u=x/(cols-1), v=y/(rows-1), a=u*2*PI
    const fold = 7*a+5*v, ridge = 31*a-10*v
    const r = .38+1.18*v+.21*sin(fold)+.04*sin(ridge)
    const z = .23*cos(fold)+.08*cos(ridge)
    const b = a+.45*v, h = .23+.77*pow(.5+.5*cos(fold+.45*sin(ridge)),2)
    base.POSITION.push(r*cos(b),r*sin(b),z)
    const t = .34*sin(5*a+4*v), r2 = r+.25*cos(fold)
    change.POSITION.push(r2*cos(b+t)-r*cos(b),r2*sin(b+t)-r*sin(b),.18*sin(fold))
    base.TEXCOORD_0.push(4*u+.12*v,v)
    base.TEXCOORD_1.push(3*u-.3*v,v)
    change.TEXCOORD_0.push(.31,-.15)
    change.TEXCOORD_1.push(-.24+.17*v,.16)
    base.COLOR_0.push(h,.08+.33*v,.025+.045*h,1)
    change.COLOR_0.push(.018-h,.39*h-.19*v,.88*h, v>.86 && v<.9 ? -1 : 0)
    accent.COLOR_0.push(-.16*v,-.2,-.07,0)
    if (skin) {
      // Adjacent vertices use different joint orders, with four blended
      // contributions. Moving the opposite endpoint changes the stroke.
      const h=.5+.5*sin(a*4+v*2)
      const blend=[(1-v)*(1-h),(1-v)*h,v*(1-h),v*h]
      for (let j=0;j<4;j++) {
        const id=(j+x+2*y)%4
        joints.push(id)
        weights.push(blend[id])
      }
    }
    if (y && x) {
      const k=y*cols+x
      indices.push(k-cols-1,k-1,k,k-cols-1,k,k-cols)
    }
  }
  function attributes(channels) {
    const out={}
    for (const [key,values] of Object.entries(channels)) {
      const n=values.length/count
      const meta={}
      if (n===3) {
        meta.min=[Infinity,Infinity,Infinity]
        meta.max=[-Infinity,-Infinity,-Infinity]
        values.forEach((x,i)=>{
          meta.min[i%3]=Math.min(meta.min[i%3],Math.fround(x))
          meta.max[i%3]=Math.max(meta.max[i%3],Math.fround(x))
        })
      }
      out[key]=add('VEC'+n,values,meta)
    }
    return out
  }
  if (baked) {
    const f = Math.fround
    for (const [key,list] of Object.entries(base)) {
      for (let i=0;i<list.length;i++) {
        const value=f(f(list[i])+f(change[key][i]))
        list[i]=key==='COLOR_0' ? Math.min(1,Math.max(0,value-.5*f(accent[key][i]))) : value
      }
    }
    if (skin) {
      for (let i=0;i<count;i++) for (let axis=0;axis<3;axis++) {
        let sum=0
        for (let j=0;j<4;j++) {
          const at=4*i+j
          sum+=weights[at]*shifts[joints[at]][axis]
        }
        base.POSITION[3*i+axis]+=sum
      }
    }
  }
  const primitive={attributes:attributes(base),indices:add('SCALAR',new Uint32Array(indices)),material:0}
  if (mode!==4) {
    primitive.mode=mode
    delete primitive.indices
  }
  doc.meshes=[{primitives:[primitive]}]
  if (!baked) {
    primitive.targets=[attributes(change),attributes(accent)]
    doc.meshes[0].weights=[0,0]
    const input=add('SCALAR',[0,1,2],{min:[0],max:[2]})
    const output=add('SCALAR',[0,0,1,-.5,0,0])
    doc.animations=[{name:'Ripple',samplers:[{input,output}],channels:[{sampler:0,target:{node:0,path:'weights'}}]}]
    if (skin) {
      primitive.attributes.JOINTS_0=add('VEC4',new Uint8Array(joints))
      primitive.attributes.WEIGHTS_0=add('VEC4',weights)
      doc.nodes[0].skin=0
      const rig=doc.nodes.push({name:'Rig',children:[]})-1
      doc.scenes[0].nodes.push(rig)
      doc.skins=[{skeleton:rig,joints:doc.nodes[rig].children}]
      const anim=doc.animations[0]
      for (const shift of shifts) {
        const node=doc.nodes.push({name:'Joint '+doc.nodes.length})-1
        doc.nodes[rig].children.push(node)
        const output=add('VEC3',[0,0,0,...shift,0,0,0])
        const sampler=anim.samplers.push({input,output})-1
        anim.channels.push({sampler,target:{node,path:'translation'}})
      }
    }
  }
  doc.buffers=[{byteLength:size,uri:'data:application/octet-stream;base64,'+Buffer.concat(data).toString('base64')}]
  return Buffer.from(JSON.stringify(doc))
}

// Check the saved snapshot against source-space positions. The four
// expanded corners of each point or segment must stay on the GPU.
function verifySnapshot(buffer,source,mode) {
  const size=buffer.readUInt32LE(12)
  const doc=JSON.parse(buffer.toString('utf8',20,20+size))
  const prim=doc.meshes[0].primitives[0]
  assert.equal(prim.mode,mode)
  assert(!doc.skins && !doc.animations && !prim.targets && prim.attributes.JOINTS_0===undefined)
  const accessor=doc.accessors[prim.attributes.POSITION]
  assert.equal(accessor.count,count)
  const view=doc.bufferViews[accessor.bufferView]
  const start=28+size+(view.byteOffset||0)+(accessor.byteOffset||0)
  const data=Buffer.from(source.buffers[0].uri.split(',')[1],'base64')
  const src=source.accessors[source.meshes[0].primitives[0].attributes.POSITION]
  const offset=source.bufferViews[src.bufferView].byteOffset||0
  let error=0
  for (let i=0;i<count;i++) for (let j=0;j<3;j++) {
    const actual=buffer.readFloatLE(start+i*(view.byteStride||12)+4*j)
    const expected=data.readFloatLE(offset+i*12+4*j)
    error=Math.max(error,Math.abs(actual-expected))
  }
  assert(error<2e-6,'baked positions differ by '+error)
  return error
}

function pattern() {
  const tile=document.createElement('canvas')
  tile.width=tile.height=256
  const ctx=tile.getContext('2d')
  const gradient=ctx.createLinearGradient(0,0,256,0)
  for (const [at,color] of [[0,'#593a81'],[.28,'#ffac72'],[.6,'#fffaf1'],[.92,'#8733aa'],[1,'#593a81']])
    gradient.addColorStop(at,color)
  ctx.fillStyle=gradient
  ctx.fillRect(0,0,256,256)
  ctx.fillStyle='#fffada'
  for (const y of [8,14,19,84,202,226,231,243]) ctx.fillRect(0,y,256,2)
  return tile.toDataURL()
}

async function compare(pair) {
  const frames=await Promise.all(pair.map(async png=>{
    const image=await createImageBitmap(await (await fetch('data:image/png;base64,'+png)).blob())
    const c=document.createElement('canvas')
    c.width=image.width
    c.height=image.height
    const ctx=c.getContext('2d')
    ctx.drawImage(image,0,0)
    return ctx.getImageData(0,0,c.width,c.height).data
  }))
  let sum=0,total=0
  for (let i=0;i<frames[0].length;i++) {
    if (i%4===3) continue
    sum+=(frames[0][i]-frames[1][i])**2
    total++
  }
  return Math.sqrt(sum/total)/255
}

// Exercise a fully dense blend surrounded by late, sparse cache samples.
// Compare each rendering with the CPU-evaluated GLB pose in the same camera.
async function cacheFrames(page,out,renderer,settle,seek) {
  const bytes=await readFile(join(out,'chromium-webgl-ray.glb'))
  const read=b=>JSON.parse(b.toString('utf8',20,20+b.readUInt32LE(12)))
  const doc=read(bytes)
  const payload=28+bytes.readUInt32LE(12)
  for(const sampler of doc.animations[0].samplers){
    const a=doc.accessors[sampler.output],view=doc.bufferViews[a.bufferView]
    assert.equal(a.count,33*32)
    const offset=payload+(a.byteOffset||0)+(view.byteOffset||0)
    for(let j=0;j<32;j++)bytes.writeFloatLE(1/32,offset+(12*32+j)*4)
  }
  const load=async(name,buffer)=>{
    await page.setInputFiles('#file',{name,mimeType:'model/gltf-binary',buffer})
    await page.waitForFunction(file=>document.querySelector('#imported').textContent===file,name)
    await page.evaluate(()=>{
      const play=document.querySelector('#play')
      if(play.textContent==='Pause')play.click()
      window.trogon.camera(1)
    })
    await settle()
  }
  const capture=async()=> (await page.screenshot({timeout:60000})).toString('base64')
  await load('dense.glb',bytes)
  const tests=[]
  for(const time of [1.65,.75,1.625]){
    await seek(time)
    const shot=await capture()
    const pose=Buffer.from(await page.evaluate(()=>new Promise(resolve=>{
      const reader=new FileReader()
      reader.onload=()=>resolve(reader.result.split(',')[1])
      reader.readAsDataURL(new Blob([window.trogon.export('pose')]))
    })),'base64')
    const baked=read(pose)
    assert(!baked.animations && !baked.meshes.some(m=>m.primitives[0].targets))
    baked.cameras=doc.cameras
    baked.scenes[0].nodes.push(baked.nodes.push(doc.nodes.find(n=>n.camera===0))-1)
    const json=Buffer.from(JSON.stringify(baked))
    const aligned=Buffer.alloc(Math.ceil(json.length/4)*4,32)
    json.copy(aligned)
    const file=Buffer.concat([pose.subarray(0,20),aligned,pose.subarray(20+pose.readUInt32LE(12))])
    file.writeUInt32LE(file.length,8)
    file.writeUInt32LE(aligned.length,12)
    tests.push({time,shot,file})
  }
  const motion=await page.evaluate(compare,[tests[0].shot,tests[1].shot])
  assert(motion>.02,'Dense key did not move the mesh')
  const results=[]
  for(const {time,shot,file} of tests){
    await load('pose-'+time+'.glb',file)
    const rms=await page.evaluate(compare,[shot,await capture()])
    assert(rms<.004,'Pose error '+rms+' at '+time)
    results.push({time,rms})
  }
  console.log(JSON.stringify({renderer,motion,results}))
}

async function run() {
  const [root,renderer='webgl',suite]=process.argv.slice(2)
  const skin=suite==='skin'
  const out=join(root,'..')
  const hardware=process.env.VIEWER_HARDWARE==='1'
  const prefix=(hardware?'hardware-':'')+renderer+(skin?'-rig':'-silk')
  const args=hardware ? ['--enable-unsafe-webgpu','--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface'] :
    ['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser=await chromium.launch({args})
  try {
    const page=await browser.newPage({viewport:{width:800,height:640}})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    page.on('console',m=>{
      if (/INVALID_|uncaptured|panic:|ERROR:/.test(m.text()) || m.type()==='error') {
        console.error(m.text().slice(0,500))
        errors.push(m.text())
      }
    })
    await page.route('**/*',route=>{
      const file=new URL(route.request().url()).pathname.slice(1)||'index.html'
      if (!['index.html','webxr.js','gallery.js','wasm_exec.js','webgpu.wasm','webgpu.wasm.gz','viewer.wasm.gz','viewer.wasm'].includes(file)) return route.abort()
      return route.fulfill({path:join(root,file)})
    })
    await page.addInitScript(()=>{
      window.updates={buffers:0,weights:0,palettes:0}
      const gl=WebGL2RenderingContext.prototype
      for (const name of ['bufferData','bufferSubData','uniform1fv','texSubImage2D']) {
        const original=gl[name]
        gl[name]=function(...args) {
          if (name==='texSubImage2D' && args[4]===4 && args[5]===4) updates.palettes++
          if (name==='uniform1fv' && args[1].length===2) updates.weights++
          if (name!=='uniform1fv' && args[0]===this.ARRAY_BUFFER) updates.buffers++
          return original.apply(this,args)
        }
      }
      if (globalThis.GPUQueue) {
        const write=GPUQueue.prototype.writeBuffer
        GPUQueue.prototype.writeBuffer=function(buffer,...args) {
          if (buffer.usage & GPUBufferUsage.VERTEX && buffer.size>=512*1024) updates.buffers++
          return write.call(this,buffer,...args)
        }
      }
    })
    await page.goto('http://localhost/?embed&renderer='+renderer)
    await page.waitForFunction(()=>window.trogon?.stats().Frames>=1,null,{timeout:60000})
    assert.equal(await page.getAttribute('body','data-renderer'),renderer)
    const image=await page.evaluate(pattern)
    const settle=async()=>page.evaluate(()=>new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(()=>requestAnimationFrame(()=>resolve())))))
    async function seek(time) {
      await page.evaluate(t=>{
        const el=document.querySelector('#seek')
        el.value=t
        el.dispatchEvent(new Event('input'))
      },time)
      await settle()
    }
    if(suite==='cache'){
      await cacheFrames(page,out,renderer,settle,seek)
      assert.deepEqual(errors,[])
      return
    }
    const shot=async label=>(await page.screenshot({timeout:60000,path:join(out,prefix+'-'+label+'.png')})).toString('base64')
    const tests=[]
    const cases=skin ? [[1,0],[0,1],[1,2],[1,3],[0,4]] : [[0,4],[1,4],[1,0],[1,3]]
    for (const [set,mode] of cases) {
      const label=mode===4 ? set : ['points','pairs','loop','lines'][mode]
      let rest,gpu,writes,snapshot
      const roundTrip=skin && (mode===0 || mode===3)
      for (const baked of [false,true]) {
        const buffer=silk(image,set,baked,mode,skin)
        const name='silk'+label+(baked?'-static':'')+'.gltf'
        if (!baked && renderer==='webgl') {
          if (!skin && mode===4 && set===1) await writeFile(join(out,'silk.gltf'),buffer)
          if (skin && (mode===0 || mode===3)) await writeFile(join(out,'rig-'+label+'.gltf'),buffer)
        }
        await page.setInputFiles('#file',{name,buffer,mimeType:'model/gltf+json'})
        try {
          await page.waitForFunction(({name,mode})=>{
            const s=window.trogon.stats()
            const ready=mode===4 ? s.Triangles===32130 : mode===0 ? s.Points===16384 : s.Lines===[0,8192,16384,16383][mode]
            return ready && document.querySelector('#imported').textContent===name
          },{name,mode},{timeout:75000})
        } catch (e) {
          console.error(await page.textContent('#status'),await page.evaluate(()=>window.trogon.stats()))
          throw e
        }
        await page.evaluate(()=>{
          window.trogon.camera(1)
          const el=document.querySelector('#play')
          if (el.textContent==='Pause') el.click()
        })
        await settle()
        if (!baked) {
          await seek(0)
          rest=await shot(label+'-rest')
          await page.evaluate(()=>{window.updates={buffers:0,weights:0,palettes:0}})
          for (let i=1;i<=8;i++) await seek(i/8)
          gpu=await shot(label+'-animated')
          writes=await page.evaluate(()=>window.updates)
          assert.equal(writes.buffers,0)
          if (renderer==='webgl') {
            assert(writes.weights>=8)
            if (skin) assert.equal(writes.palettes,8)
          }
          if (roundTrip) {
            const save=async format=>Buffer.from(await page.evaluate(async type=>{
              const data=window.trogon.export(type)
              return new Promise((resolve,reject)=>{
                const reader=new FileReader()
                reader.onload=()=>resolve(reader.result.split(',')[1])
                reader.onerror=()=>reject(reader.error)
                reader.readAsDataURL(new Blob([data]))
              })
            },format),'base64')
            const file='rig-'+label+'.glb'
            const animated=await save('glb')
            snapshot=await save('pose')
            const doc=JSON.parse(animated.toString('utf8',20,20+animated.readUInt32LE(12)))
            const p=doc.meshes[0].primitives[0]
            assert.equal(p.mode,mode)
            assert.equal(doc.skins[0].joints.length,4)
            assert.equal(doc.animations[0].channels.length,5)
            assert.equal(p.targets.length,2)
            for (const attr of ['JOINTS_0','WEIGHTS_0','POSITION']) assert.equal(doc.accessors[p.attributes[attr]].count,count)
            if (renderer==='webgl') {
              await writeFile(join(out,file),animated)
              await writeFile(join(out,'rig-'+label+'-pose.glb'),snapshot)
            }
            await page.setInputFiles('#file',{name:file,buffer:animated,mimeType:'model/gltf-binary'})
            await page.waitForFunction(name=>document.querySelector('#imported').textContent===name,file)
            await page.evaluate(()=>{
              window.trogon.camera(1)
              const play=document.querySelector('#play')
              if (play.textContent==='Pause') play.click()
            })
            await seek(0)
            const start=await shot(label+'-reload-rest')
            await seek(1)
            const end=await shot(label+'-reload')
            writes.reload=Math.max(await page.evaluate(compare,[start,rest]),await page.evaluate(compare,[end,gpu]))
            assert(writes.reload<.005,'GLB round-trip RMS '+writes.reload)
          }
        } else {
          const control=await shot(label+'-static')
          if (roundTrip) writes.poseError=verifySnapshot(snapshot,JSON.parse(buffer),mode)
          const rms=await page.evaluate(compare,[gpu,control])
          const motion=await page.evaluate(compare,[rest,gpu])
          tests.push({set,mode,rms,motion,...writes})
          assert(motion>.05 && rms<.005,JSON.stringify(tests))
        }
      }
    }
    console.log(JSON.stringify({renderer,skin,vertices:count,triangles:32130,seeks:8,tests}))
    assert.deepEqual(errors,[])
  } finally {
    await browser.close()
  }
}
run().catch(e=>{console.error(e);process.exitCode=1})
