// Load a point-only PLY into the standalone viewer and verify an edited
// round trip. Pass the build directory followed by the path to the scan.
const {chromium}=require('playwright')
const assert=require('node:assert/strict')
const {readFile,writeFile}=require('node:fs/promises')
const {resolve,join}=require('node:path')
const {pathToFileURL}=require('node:url')

async function run(){
  const [dir,path]=process.argv.slice(2)
  const data=await readFile(path)
  const count=Number(data.toString('ascii',0,65536).match(/element vertex (\d+)/)?.[1])
  assert(count>0)
  const hardware=process.env.VIEWER_HARDWARE==='1'
  const browser=await chromium.launch({args:hardware?
    ['--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']:
    ['--enable-unsafe-swiftshader','--use-angle=swiftshader']})
  try {
    const page=await browser.newPage({viewport:{width:1280,height:828}})
    const errors=[]
    page.on('pageerror',e=>errors.push(e.message))
    await page.goto(pathToFileURL(resolve(dir,'Trogon-Viewer.html')).href)
    await page.waitForFunction(()=>window.trogon?.stats().Instances>0)
    const adapter=await page.evaluate(()=>{
      const gl=document.querySelector('canvas').getContext('webgl2')
      const ext=gl.getExtension('WEBGL_debug_renderer_info')
      return ext && gl.getParameter(ext.UNMASKED_RENDERER_WEBGL)
    })
    if(hardware) assert(adapter && !/swiftshader|llvmpipe|software/i.test(adapter))
    await page.setInputFiles('#file',path)
    await page.waitForFunction(n=>window.trogon.stats().Points===n,count)
    const first=await page.evaluate(()=>window.trogon.stats())
    assert.equal(first.Instances,1)
    assert.equal(first.Triangles,0)
    assert.equal(first.ShadowDraws,0)
    assert.equal(first.Draws,Math.ceil(count/65536))
    await page.locator('#stroke').evaluate(el=>{el.value='1.5';el.dispatchEvent(new Event('input'))})
    await page.waitForFunction(n=>window.trogon.stats().Frames>n,first.Frames)
    assert.equal(await page.textContent('#pixels'),'1.5 px')
    const current=await page.evaluate(()=>window.trogon.stats().Frames)
    await page.locator('canvas').hover()
    await page.mouse.wheel(0,-340)
    await page.waitForFunction(n=>window.trogon.stats().Frames>n,current)
    assert.equal(await page.evaluate(()=>window.trogon.stats().UploadBytes),0)
    const prefix=hardware?'hardware-cloud':'cloud'
    await page.screenshot({path:join(dir,'..',prefix+'.png')})
    const [download]=await Promise.all([page.waitForEvent('download'),page.click('#save')])
    const glb=await readFile(await download.path())
    const doc=JSON.parse(glb.toString('utf8',20,20+glb.readUInt32LE(12)))
    assert.equal(doc.meshes.length,1)
    const primitive=doc.meshes[0].primitives[0]
    assert.equal(primitive.mode,0)
    assert.equal(doc.accessors[primitive.indices].count,count)
    assert.equal(doc.materials[primitive.material].extras.trogon.pointSize,1.5)
    await writeFile(join(dir,'..',prefix+'.glb'),glb)
    await page.setInputFiles('#file',{name:'saved.glb',buffer:glb,mimeType:'model/gltf-binary'})
    await page.waitForFunction(n=>document.querySelector('#imported').textContent==='saved.glb' && window.trogon.stats().Frames>n,first.Frames+1)
    assert.equal(await page.inputValue('#stroke'),'1.5')
    assert.equal(await page.evaluate(()=>window.trogon.stats().Points),count)
    assert.deepEqual(errors,[])
    console.log(JSON.stringify({adapter,points:count,draws:first.Draws,instances:first.Instances,glbBytes:glb.length}))
  } finally {await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
