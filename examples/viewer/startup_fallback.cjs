// Run with node startup_fallback.cjs <build directory> [webgl|webgpu].
const assert=require('node:assert/strict')
const {join}=require('node:path')
const {readFile}=require('node:fs/promises')
const {chromium}=require('playwright')

async function run(root,renderer='webgl') {
  const gpu=renderer==='webgpu'
  const args=gpu?['--enable-unsafe-webgpu','--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']
    :['--enable-unsafe-swiftshader','--use-angle=swiftshader']
  const browser=await chromium.launch({args})
  try {
    const binary=gpu?'webgpu.wasm':'viewer.wasm'
    for(const mode of ['compressed','missing','truncated']){
      const page=await browser.newPage()
      const requests=[],errors=[]
      page.on('pageerror',e=>errors.push(e.message))
      await page.route('**/*',async route=>{
        const name=new URL(route.request().url()).pathname.slice(1)||'index.html'
        if(name===binary+'.gz'){
          requests.push(name)
          if(mode==='missing')return route.fulfill({status:404})
          const bytes=await readFile(join(root,name))
          return route.fulfill({contentType:'application/gzip',body:mode==='truncated'?bytes.subarray(0,50):bytes})
        }
        if(name===binary)requests.push(name)
        else if(!['index.html','webxr.js','gallery.js','wasm_exec.js'].includes(name))return route.abort()
        return route.fulfill({path:join(root,name)})
      })
      await page.goto('http://localhost/?renderer='+renderer)
      await page.waitForFunction(()=>window.trogon?.stats().Frames>0,null,{timeout:45000})
      assert.equal(await page.getAttribute('body','data-renderer'),renderer)
      assert.deepEqual(requests,mode==='compressed'?[binary+'.gz']:[binary+'.gz',binary])
      assert.deepEqual(errors,[])
      console.log(mode,requests.join(' → '),'first frame OK')
      await page.close()
    }
  } finally {await browser.close()}
}
run(...process.argv.slice(2)).catch(e=>{console.error(e);process.exitCode=1})
