// node motion_benchmark.cjs <build directory> <tidal-motion.glb>
// Compare a local WebGL 2 viewer and Three.js on the same baked clip.
// Measures complete browser frames, including each player's normal overhead.
const assert = require('node:assert/strict')
const {readFile} = require('node:fs/promises')
const {dirname,join} = require('node:path')
const {chromium} = require('playwright')

async function run(dir,model){
  const lib=dirname(require.resolve('three'))
  const files=new Map([
    ['/three.module.js',join(lib,'three.module.js')],
    ['/three.core.js',join(lib,'three.core.js')],
    ['/loaders/GLTFLoader.js',join(lib,'../examples/jsm/loaders/GLTFLoader.js')],
    ['/utils/BufferGeometryUtils.js',join(lib,'../examples/jsm/utils/BufferGeometryUtils.js')],
    ['/utils/SkeletonUtils.js',join(lib,'../examples/jsm/utils/SkeletonUtils.js')],
    ['/motion.glb',model],
    ['/trogon',join(dir,'Trogon-Viewer.html')]
  ])
  const hardware=process.env.VIEWER_HARDWARE==='1'
  const args=hardware?['--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']
    :['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser=await chromium.launch({args:[...args,'--enable-precise-memory-info']})
  const errors=[]
  async function sample(engine){
    const page=await browser.newPage({viewport:{width:960,height:640},deviceScaleFactor:1})
    try {
      page.on('pageerror',e=>errors.push(e.message))
      await page.route('**/*',async route=>{
        const path=new URL(route.request().url()).pathname
        if(path==='/three')return route.fulfill({contentType:'text/html',body:'<style>body{margin:0}</style><script type="importmap">{"imports":{"three":"/three.module.js"}}</script>'})
        if(!files.has(path))return route.abort()
        const contentType=path.endsWith('.glb')?'model/gltf-binary':path.endsWith('.js')?'text/javascript':'text/html'
        await route.fulfill({contentType,body:await readFile(files.get(path))})
      })
      await page.goto('http://localhost/'+engine+'?embed=1')
      if(engine==='trogon'){
        await page.waitForFunction(()=>window.trogon?.stats().Frames>0)
        await page.evaluate(()=>{
          const shadows=document.querySelector('#shadows')
          shadows.checked=false
          shadows.dispatchEvent(new Event('change'))
          trogon.load(location.origin+'/motion.glb')
        })
        await page.waitForFunction(()=>trogon.stats().Triangles===5180&&document.querySelector('#clip option')?.textContent==='Vertex motion')
        await page.evaluate(()=>{window.sampleFrame=()=>trogon.stats().Frames})
      } else {
        await page.evaluate(async()=>{
          const T=await import('three')
          const {GLTFLoader}=await import('/loaders/GLTFLoader.js')
          const {scene,animations}=await new GLTFLoader().loadAsync('/motion.glb')
          const renderer=new T.WebGLRenderer({antialias:true,alpha:true})
          renderer.setSize(960,640)
          renderer.setClearColor(0xe1e5e9)
          document.body.append(renderer.domElement)
          const light=new T.DirectionalLight(0xffffff,2)
          light.position.set(.44,.78,.8)
          scene.add(light,new T.AmbientLight(0xffffff,.6))
          const box=new T.Box3().setFromObject(scene,true)
          const target=box.getCenter(new T.Vector3())
          const radius=box.getSize(new T.Vector3()).length()*.5
          const camera=new T.PerspectiveCamera(36,1.5,radius*.002,1000)
          camera.position.set(1.6,1.1,4).setLength(1.05*radius/Math.sin(Math.PI/10)).add(target)
          camera.lookAt(target)
          const mixer=new T.AnimationMixer(scene)
          mixer.clipAction(animations[0]).play()
          let start,frames=0
          function frame(time){
            start??=time
            mixer.setTime((time-start)/1000)
            renderer.render(scene,camera)
            if(renderer.info.render.triangles!==5180)throw new Error('Unexpected triangle count')
            frames++
            requestAnimationFrame(frame)
          }
          requestAnimationFrame(frame)
          window.sampleFrame=()=>frames
          window.revision=T.REVISION
        })
      }
      await page.waitForTimeout(1500)
      const result=await page.evaluate(async()=>{
        const canvas=document.querySelector('canvas')
        const gl=canvas.getContext('webgl2')
        const ext=gl.getExtension('WEBGL_debug_renderer_info')
        const adapter=ext&&gl.getParameter(ext.UNMASKED_RENDERER_WEBGL)
        const next=()=>new Promise(resolve=>requestAnimationFrame(()=>resolve(performance.now())))
        const times=[]
        let prev=await next(),start=prev,initial=sampleFrame(),last=initial
        while(prev-start<3000){
          const now=await next()
          const current=sampleFrame()
          if(current!==last){
            times.push(now-prev)
            last=current
            prev=now
          }else if(now-prev>5000)throw new Error('Animation stopped')
        }
        times.sort((a,b)=>a-b)
        return {adapter,revision:window.revision,width:gl.drawingBufferWidth,height:gl.drawingBufferHeight,
          frames:last-initial,fps:(last-initial)*1000/(prev-start),medianMs:times[Math.floor(times.length*.5)],
          p95Ms:times[Math.floor(times.length*.95)],jsHeapBytes:performance.memory?.usedJSHeapSize}
      })
      assert.equal(result.width,960)
      assert.equal(result.height,640)
      if(hardware)assert.doesNotMatch(result.adapter,/swiftshader|llvmpipe/i)
      return {engine,...result}
    } finally {await page.close()}
  }
  try {
    const runs=[]
    for(const engine of ['trogon','three','three','trogon'])runs.push(await sample(engine))
    assert.deepEqual(errors,[])
    console.log(JSON.stringify({browser:browser.version(),runs},null,2))
  } finally {await browser.close()}
}
run(...process.argv.slice(2)).catch(error=>{console.error(error);process.exitCode=1})
