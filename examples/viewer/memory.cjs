// node memory.cjs <build directory> <tidal-motion.glb>
// Run separately from the frame benchmark. These probes instrument uploads.
const {chromium}=require('playwright')
const {join}=require('node:path')
const assert=require('node:assert/strict')

async function check(root,model){
  const args=process.env.VIEWER_HARDWARE==='1'
    ?['--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']
    :['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser=await chromium.launch({args:[...args,'--enable-precise-memory-info']})
  try{
    const page=await browser.newPage({viewport:{width:960,height:640}})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    await page.route('**/*',r=>{
      switch(new URL(r.request().url()).pathname){
        case '/':return r.fulfill({path:join(root,'Trogon-Viewer.html')})
        case '/motion.glb':return r.fulfill({path:model})
        default:return r.abort()
      }
    })
    await page.addInitScript(()=>{
      for(const key of ['instantiate','instantiateStreaming']){
        const instantiate=WebAssembly[key]
        WebAssembly[key]=async(...args)=>{
          const result=await instantiate(...args)
          if(result.instance?.exports.mem)window.linear=result.instance.exports.mem
          return result
        }
      }
      // Keep a weak reference to upload buffers so the probe cannot retain them.
      const seen=new WeakSet()
      const uploads=window.uploads={buffers:0,largest:0,rows:0}
      const gl=WebGL2RenderingContext.prototype
      for(const key of ['texImage2D','texSubImage2D']){
        const send=gl[key]
        gl[key]=function(...args){
          const data=args[8]
          if(data instanceof Float32Array){
            if(!seen.has(data.buffer)){
              seen.add(data.buffer)
              uploads.buffers++
            }
            uploads.largest=Math.max(uploads.largest,data.buffer.byteLength)
            uploads.rows+=args[key==='texImage2D'?4:5]
          }
          return send.apply(this,args)
        }
      }
    })
    await page.goto('http://localhost/?embed=1')
    await page.waitForFunction(()=>window.trogon?.stats().Frames>0)
    await page.evaluate(()=>{
      const shadows=document.querySelector('#shadows')
      shadows.checked=false
      shadows.dispatchEvent(new Event('change'))
    })
    const runs=[]
    for(let i=0;i<4;i++){
      await page.evaluate(()=>trogon.load(location.origin+'/motion.glb'))
      await page.waitForFunction(()=>trogon.stats().Triangles===5180&&document.querySelector('#clip option')?.textContent==='Vertex motion')
      await page.waitForTimeout(800)
      const sample=await page.evaluate(()=>({
        wasmBytes:linear.buffer.byteLength,jsHeapBytes:performance.memory.usedJSHeapSize,
        ...uploads,glError:document.querySelector('canvas').getContext('webgl2').getError()
      }))
      assert.equal(sample.glError,0)
      assert.equal(sample.buffers,1,'reloaded a model into a new staging buffer')
      assert(sample.largest<=256*1024,'unbounded staging allocation')
      assert(sample.rows>(runs.at(-1)?.rows||0),'missing texture data')
      runs.push(sample)
      await page.evaluate(()=>trogon.example('radio'))
      await page.waitForFunction(()=>trogon.stats().Triangles===3800)
    }
    // A non-byte stream (e.g. a custom fetch implementation) rejects a
    // BYOB reader. Reopen the same clip through an ordinary stream.
    await page.evaluate(()=>{
      const fetch=window.fetch
      window.fetch=async(...args)=>{
        const res=await fetch(...args)
        const reader=res.body.getReader()
        const stream=new ReadableStream({async pull(controller){
          const {done,value}=await reader.read()
          if(done)controller.close()
          else controller.enqueue(value)
        }})
        return new Response(stream,{headers:res.headers})
      }
      trogon.load(location.origin+'/motion.glb')
    })
    await page.waitForFunction(()=>trogon.stats().Triangles===5180)
    assert.deepEqual(errors,[])
    console.log(JSON.stringify({browser:browser.version(),runs,ordinaryStream:true},null,2))
  }finally{await browser.close()}
}
check(...process.argv.slice(2)).catch(e=>{console.error(e);process.exitCode=1})
