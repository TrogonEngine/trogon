// Run after smoke.cjs and generating Solstice.scene from the gallery.
const {chromium}=require('playwright')
const {readFile}=require('node:fs/promises')
const {dirname,join}=require('node:path')
const assert=require('node:assert/strict')

async function run(out,vertices) {
  const lib=dirname(require.resolve('three'))
  const files=new Map([
    ['/three.module.js',join(lib,'three.module.js')],
    ['/three.core.js',join(lib,'three.core.js')],
    ['/loaders/GLTFLoader.js',join(lib,'../examples/jsm/loaders/GLTFLoader.js')],
    ['/utils/BufferGeometryUtils.js',join(lib,'../examples/jsm/utils/BufferGeometryUtils.js')],
    ['/utils/SkeletonUtils.js',join(lib,'../examples/jsm/utils/SkeletonUtils.js')],
    ['/wind.glb',join(out,'chromium-webgl-wind.glb')],
    ['/wind-pose.glb',join(out,'chromium-webgl-wind-pose.glb')],
    ['/globe.glb',join(out,'chromium-webgl-solstice.glb')],
    ['/study.json',join(out,'Solstice.scene')]
  ])
  const browser=await chromium.launch({args:['--enable-unsafe-swiftshader','--use-angle=swiftshader']})
  try {
    const page=await browser.newPage({viewport:{width:800,height:640}})
    await page.route('**/*',async route=>{
      const path=new URL(route.request().url()).pathname
      if(path==='/')return route.fulfill({contentType:'text/html',body:'<style>body{margin:0}</style><script type="importmap">{"imports":{"three":"/three.module.js"}}</script>'})
      if(!files.has(path))return route.abort()
      const contentType=path.endsWith('.glb')?'model/gltf-binary':path.endsWith('.json')?'application/json':'text/javascript'
      return route.fulfill({contentType,body:await readFile(files.get(path))})
    })
    await page.goto('http://localhost/')
    if(vertices){
      const result=await page.evaluate(async()=>{
        const T=await import('three')
        const {GLTFLoader}=await import('/loaders/GLTFLoader.js')
        const load=async path=>{
          const {scene}=await new GLTFLoader().loadAsync(path)
          scene.updateMatrixWorld(true)
          let fabric
          scene.traverse(o=>{if(o.isMesh&&o.material.map)fabric=o})
          return {scene,fabric}
        }
        const {scene,fabric}=await load('/wind.glb')
        const pose=(await load('/wind-pose.glb')).fabric
        const count=fabric.geometry.attributes.position.count
        if(pose.geometry.attributes.position.count!==count)throw Error('Vertex count changed')
        const world=(object,i)=>object.getVertexPosition(i,new T.Vector3()).applyMatrix4(object.matrixWorld)
        let maxPoseError=0,maxAnalyticError=0,maxTravel=0
        for(let i=0;i<count;i++){
          const pt=world(fabric,i)
          maxPoseError=Math.max(maxPoseError,pt.distanceTo(world(pose,i)))
          const attr=fabric.geometry.attributes.uv
          const u=attr.getX(i),v=attr.getY(i)
          const time=.375*3.25
          const a=8*u+1.4*v-time,b=15*u-2.8*v-1.8*time
          const expected=new T.Vector3(u-.5-.05*u*u,
            v-.5+u*u*(.75*(.074*Math.cos(a)+.024*Math.cos(b))-.08),
            .75*u*(.28*Math.sin(a)+.083*Math.sin(b))).applyMatrix4(fabric.matrixWorld)
          maxAnalyticError=Math.max(maxAnalyticError,expected.distanceTo(pt))
          maxTravel=Math.max(maxTravel,Math.abs(pt.z))
        }
        const camera=new T.PerspectiveCamera(39,800/640,.01,100)
        camera.position.set(1.44,2.52,4.97)
        camera.lookAt(-.16,1.55,0)
        const sun=new T.DirectionalLight(0xffefdc,2.2)
        sun.position.set(3,4,5)
        scene.add(sun,new T.HemisphereLight(0xffffff,0xc1d5e4,2.4))
        const renderer=new T.WebGLRenderer({antialias:true,preserveDrawingBuffer:true})
        renderer.setSize(800,640)
        renderer.setClearColor(0xdfe5eb)
        document.body.appendChild(renderer.domElement)
        renderer.render(scene,camera)
        return {three:T.REVISION,count,targets:fabric.morphTargetInfluences.length,maxPoseError,maxAnalyticError,maxTravel,triangles:renderer.info.render.triangles}
      })
      assert.equal(result.count,65*41)
      assert.equal(result.targets,5)
      assert.equal(result.triangles,8392)
      assert(result.maxPoseError<1e-5 && result.maxAnalyticError<1e-5 && result.maxTravel>.1)
      await page.screenshot({path:join(out,'three-wind.png')})
      console.log(JSON.stringify(result,null,2))
      return
    }
    const result=await page.evaluate(async()=>{
      const T=await import('three')
      const {GLTFLoader}=await import('/loaders/GLTFLoader.js')
      const {scene}=await new GLTFLoader().loadAsync('/globe.glb')
      const source=(await (await fetch('/study.json')).json()).textures[0]
      const original=atob(source.rgba)
      let meshes=0,triangles=0,globe
      scene.traverse(o=>{
        if(!o.isMesh)return
        meshes++
        triangles+=(o.geometry.index||o.geometry.attributes.position).count/3
        if(o.material.map)globe=o
      })
      const map=globe.material.map
      const {width,height}=map.image
      const ctx=document.createElement('canvas').getContext('2d')
      ctx.canvas.width=width
      ctx.canvas.height=height
      ctx.drawImage(map.image,0,0)
      const pixels=ctx.getImageData(0,0,width,height).data
      if(width!==source.width||height!==source.height||pixels.length!==original.length)throw Error('Image dimensions changed')
      let mismatched=0
      for(let i=0;i<pixels.length;i++)if(pixels[i]!==original.charCodeAt(i))mismatched++
      const camera=new T.PerspectiveCamera(40,800/640,.01,200)
      camera.position.set(1.48,2.38,4.02)
      camera.lookAt(0,.96,0)
      const render=new T.WebGLRenderer({antialias:true,preserveDrawingBuffer:true})
      render.setSize(800,640)
      render.setClearColor(0xdfe5eb)
      document.body.appendChild(render.domElement)
      const sun=new T.DirectionalLight(0xffefdc,2.1)
      sun.position.set(3,5,3)
      scene.add(sun,new T.HemisphereLight(0xffffff,0xc1d5e4,2.6))
      render.render(scene,camera)
      return {three:T.REVISION,meshes,triangles,width,height,mismatched,pixels:width*height,
        srgb:map.colorSpace===T.SRGBColorSpace,white:globe.material.color.getHex()===0xffffff,trianglesDrawn:render.info.render.triangles}
    })
    assert.equal(result.meshes,6)
    assert.equal(result.triangles,4848)
    assert.equal(result.trianglesDrawn,4848)
    assert.equal(result.mismatched,0)
    assert(result.white&&result.srgb)
    await page.screenshot({path:join(out,'three-solstice.png')})
    console.log(JSON.stringify(result,null,2))
  } finally {await browser.close()}
}

run(process.argv[2],process.argv[3]==='--vertices').catch(error=>{console.error(error);process.exitCode=1})
