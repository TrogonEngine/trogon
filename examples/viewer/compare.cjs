// node examples/viewer/compare.cjs dist/viewer [chromium|firefox]
// Use a local three installation. Both cases orbit 2,304 identical columns
// sequentially at the same resolution, with one instanced draw and no shadows.
const {chromium,firefox} = require('playwright')
const {readFile,writeFile} = require('node:fs/promises')
const {join,dirname} = require('node:path')
const assert = require('node:assert/strict')

async function run() {
  const [root,engine='chromium']=process.argv.slice(2)
  const hardware=process.env.VIEWER_HARDWARE==='1'
  const args=hardware?['--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']:['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser=await ({chromium,firefox})[engine].launch(engine==='chromium'?{args}: {})
  try {
    const page=await browser.newPage({viewport:{width:1056,height:570}})
    const three=dirname(require.resolve('three'))
    const docs=new Map([
      ['index.html','text/html'],['viewer.wasm.gz','application/gzip'],['viewer.wasm','application/wasm'],
      ['webxr.js','text/javascript'],['gallery.js','text/javascript'],['wasm_exec.js','text/javascript'],['three.module.js','text/javascript'],['three.core.js','text/javascript']
    ])
    await page.route('**/*',async route=>{
      const file=new URL(route.request().url()).pathname.slice(1)
      if(!file) return route.fulfill({contentType:'text/html',body:`
        <meta charset="utf-8"><style>
        body{background:#fafbfb;margin:16px;display:flex;gap:16px;color:#20272e;font:16px system-ui}iframe,canvas{border:0;width:504px;height:504px}
        h1{font-size:17px;margin:0 0 9px}
        </style><section><h1>Trogon</h1><iframe src="index.html?embed"></iframe></section>
        <section><h1>Three.js</h1><canvas></canvas></section>`})
      if (!docs.has(file)) return route.abort()
      await route.fulfill({contentType:docs.get(file),body:await readFile(join(file.startsWith('three.')?three:root,file))})
    })
    await page.goto('http://localhost/')
    await page.waitForFunction(()=>frames[0].trogon)
    const result=await page.evaluate(async()=>{
      const T=await import('/three.module.js')
      const frame=frames[0], api=frame.trogon
      frame.document.querySelector('#shadows').click()
      api.example('columns')
      const renderer=new T.WebGLRenderer({canvas:document.querySelector('canvas'),antialias:true,alpha:false})
      renderer.setSize(504,504)
      renderer.toneMapping=T.ACESFilmicToneMapping
      const camera=new T.PerspectiveCamera(36,1,.01,1000)
      const scene=new T.Scene()
      scene.background=new T.Color(0xe1e5e9)
      const light=new T.DirectionalLight(0xffffff,3)
      light.position.set(.44,.78,.8)
      scene.add(light,new T.HemisphereLight(0xffffff,0xcacada,.95))
      const mesh=new T.InstancedMesh(new T.BoxGeometry(.086,1,.086),new T.MeshStandardMaterial({color:0x1a9195,roughness:.36,metalness:.35}),2304)
      const matrix=new T.Matrix4()
      for(let i=0;i<48;i++) for(let j=0;j<48;j++){
        const x=i*.10-2.35,z=j*.10-2.35,r=Math.hypot(x,z)
        const h=.68+.47*Math.cos(r*6.4)*Math.exp(-r*.27)
        mesh.setMatrixAt(i*48+j,matrix.makeScale(1,h,1).setPosition(x,h*.5-.6,z))
      }
      mesh.instanceMatrix.needsUpdate=true
      scene.add(mesh)
      const bounds=new T.Box3().setFromObject(mesh)
      const center=bounds.getCenter(new T.Vector3())
      const offset=new T.Vector3(2,3,3).setLength(1.05*bounds.getSize(new T.Vector3()).length()*.5/Math.sin(Math.PI/10))
      const up=new T.Vector3(0,1,0)
      const next=()=>new Promise(resolve=>requestAnimationFrame(resolve))
      const measure=async draw=>{
        const times=[]
        for(let i=0;i<48;i++){
          const start=performance.now()
          await draw()
          if(i>=8)times.push(performance.now()-start)
        }
        times.sort((a,b)=>a-b)
        return {samples:times.length,medianMS:times[20],p95MS:times[37],meanMS:times.reduce((a,b)=>a+b)/times.length}
      }
      await next()
      const trogon=await measure(async()=>{
        const frameID=api.stats().Frames
        api.orbit(.012,0)
        do {await next()} while(api.stats().Frames===frameID)
      })
      const three=await measure(async()=>{
        camera.position.copy(center).add(offset.applyAxisAngle(up,.012))
        camera.lookAt(center)
        renderer.render(scene,camera)
        await next()
      })
      const gl=renderer.getContext(),info=gl.getExtension('WEBGL_debug_renderer_info')
      return {adapter:info?gl.getParameter(info.UNMASKED_RENDERER_WEBGL):'unknown',threeRevision:T.REVISION,
        size:504,warmup:8,trogon:{...trogon,...api.stats()},three:{...three,Draws:renderer.info.render.calls,Triangles:renderer.info.render.triangles}}
    })
    for(const data of [result.three,result.trogon]) {
      assert.equal(data.Draws,1)
      assert.equal(data.Triangles,27648)
    }
    if(hardware) assert.doesNotMatch(result.adapter,/unknown|llvmpipe|swiftshader/i)
    const base=join(root,'..',engine+(hardware?'-hardware':'')+'-comparison')
    await page.screenshot({path:base+'.png'})
    await writeFile(base+'.json',JSON.stringify(result,null,2)+'\n')
    console.log(result)
  } finally {await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
