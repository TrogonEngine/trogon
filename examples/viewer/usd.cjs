// Run after smoke.cjs. Check both directions with the installed Three.js.
const {chromium}=require('playwright')
const {readFile,writeFile}=require('node:fs/promises')
const {join,dirname}=require('node:path')
const {pathToFileURL}=require('node:url')
const assert=require('node:assert/strict')

async function main(){
  const dir=process.argv[2]
  const base=dirname(require.resolve('three'))
  const files=new Map()
  for(const name of ['three.module.js','three.core.js'])files.set('/'+name,join(base,name))
  for(const name of ['loaders/GLTFLoader.js','loaders/USDLoader.js','loaders/usd/USDComposer.js',
    'loaders/usd/USDAParser.js','loaders/usd/USDCParser.js','libs/fflate.module.js',
    'exporters/USDZExporter.js','utils/BufferGeometryUtils.js','utils/SkeletonUtils.js']){
    files.set('/'+name,join(base,'../examples/jsm',name))
  }
  for(const ext of ['usdz','usda','glb']){
    files.set('/orbit.'+ext,join(dir,'chromium-webgl-orbit.'+ext))
  }
  const browser=await chromium.launch({args:['--enable-unsafe-swiftshader','--use-angle=swiftshader']})
  try{
    const page=await browser.newPage()
    await page.route('http://localhost/**',async route=>{
      const path=new URL(route.request().url()).pathname
      if(path==='/')return route.fulfill({contentType:'text/html',body:
        '<script type="importmap">{"imports":{"three":"/three.module.js"}}</script>'})
      if(!files.has(path))return route.abort()
      await route.fulfill({contentType:path.endsWith('.js')?'text/javascript':'application/octet-stream',
        body:await readFile(files.get(path))})
    })
    await page.goto('http://localhost/')
    const result=await page.evaluate(async()=>{
      const T=await import('three')
      const {USDLoader}=await import('/loaders/USDLoader.js')
      const {USDZExporter}=await import('/exporters/USDZExporter.js')
      const {GLTFLoader}=await import('/loaders/GLTFLoader.js')
      const usd=new USDLoader()
      const {scene,animations}=await new GLTFLoader().loadAsync('/orbit.glb')
      const mixer=new T.AnimationMixer(scene)
      mixer.clipAction(animations[0]).play()
      mixer.setTime(1)
      function stats(root){
        root.updateMatrixWorld(true)
        const bounds=new T.Box3()
        let meshes=0,triangles=0,maps=0
        const p=new T.Vector3()
        root.traverse(o=>{
          if(!o.isMesh)return
          meshes++
          const pos=o.geometry.attributes.position
          if(o.material.map)maps++
          triangles+=(o.geometry.index||pos).count/3
          for(let i=0;i<pos.count;i++)bounds.expandByPoint(p.fromBufferAttribute(pos,i).applyMatrix4(o.matrixWorld))
        })
        return {meshes,triangles,maps,bounds:[...bounds.min,...bounds.max]}
      }
      const output={three:T.REVISION,glb:stats(scene)}
      for(const ext of ['usda','usdz']){
        const root=await usd.loadAsync('/orbit.'+ext)
        output[ext]=stats(root)
        output[ext].error=Math.max(...output[ext].bounds.map((v,i)=>Math.abs(v-output.glb.bounds[i])))
      }
      // Three.js writes references to separate geometry layers in the zip.
      const source=new T.Scene()
      const geo=new T.BoxGeometry(1,2,3)
      const mat=new T.MeshStandardMaterial({color:0xf57428,metalness:.4,roughness:.23})
      for(const x of [-2,2]){
        const part=new T.Mesh(geo,mat)
        part.name=x<0?'Left':'Right'
        part.position.set(x,1,0)
        source.add(part)
      }
      source.updateMatrixWorld(true)
      const data=await new USDZExporter().parseAsync(source)
      return {...output,archive:Array.from(data)}
    })
    const bytes=Buffer.from(result.archive)
    delete result.archive
    await writeFile(join(dir,'three-boxes.usdz'),bytes)
    await page.goto(pathToFileURL(join(dir,process.argv[3]||'release','Trogon-Viewer.html')).href)
    await page.waitForFunction(()=>window.trogon?.stats().Frames>0)
    await page.setInputFiles('#file',{name:'boxes.usdz',mimeType:'model/vnd.usdz+zip',buffer:bytes})
    await page.waitForFunction(()=>document.querySelector('#cancel').hidden)
    result.fromThree=await page.textContent('#status')
    if(result.fromThree==='2 meshes · 24 triangles'){
      const reexport=Buffer.from(await page.evaluate(()=>Array.from(window.trogon.export('glb'))))
      await writeFile(join(dir,'three-boxes.glb'),reexport)
      const glb=JSON.parse(reexport.toString('utf8',20,20+reexport.readUInt32LE(12)))
      result.roughness=glb.materials[0].pbrMetallicRoughness.roughnessFactor
      result.metallic=glb.materials[0].pbrMetallicRoughness.metallicFactor
      result.uniqueMeshes=glb.meshes.length
      result.instances=glb.nodes.filter(n=>n.mesh===0).length
      result.translations=['Left','Right'].map(name=>glb.nodes.find(n=>n.name===name).matrix.slice(12,15))
    }
    console.log(JSON.stringify(result,null,2))
    for(const key of ['usdz','usda']){
      assert.equal(result[key].meshes,14)
      assert.equal(result[key].triangles,7808)
      assert(Number.isFinite(result[key].error)&&result[key].error<.0001)
    }
    assert.equal(result.glb.maps,1)
    assert.equal(result.usda.maps,0)
    assert.equal(result.usdz.maps,1)
    assert.equal(result.fromThree,'2 meshes · 24 triangles')
    assert(Math.abs(result.metallic-.4)<1e-5&&Math.abs(result.roughness-.23)<1e-5)
    assert.equal(result.uniqueMeshes,1)
    assert.equal(result.instances,2)
    assert.deepEqual(result.translations,[[-2,1,0],[2,1,0]])
  }finally{await browser.close()}
}
main().catch(e=>{console.error(e);process.exitCode=1})
