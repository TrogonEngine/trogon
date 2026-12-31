// Run with Playwright and a directory produced by build-web.sh.
const { chromium, firefox, webkit } = require('playwright')
const { createServer } = require('node:http')
const { readFile, writeFile } = require('node:fs/promises')
const { join } = require('node:path')
const assert = require('node:assert/strict')

async function run() {
  const [root, engine = 'chromium', renderer = 'webgl'] = process.argv.slice(2)
  const files = new Set(['index.html', 'wasm_exec.js', 'viewer.wasm', 'viewer.wasm.gz', 'webgpu.wasm'])
  let exported
  const server = createServer(async (req, res) => {
    const file = new URL(req.url, 'http://localhost').pathname.slice(1) || 'index.html'
    if (file === 'sample.glb' && exported) return res.end(exported)
    if (file === 'studio.hdr') {
      return res.end(Buffer.concat([Buffer.from('#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 2 +X 4\n'), Buffer.alloc(32, 128)]))
    }
    if (!files.has(file)) return res.writeHead(404).end()
    try {
      const data = await readFile(join(root, file))
      const type = file.endsWith('.wasm') ? 'application/wasm' : file.endsWith('.js') ? 'text/javascript' : 'text/html'
      res.writeHead(200, {'Content-Type':type})
      res.end(data)
    } catch { res.writeHead(404).end() }
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  let browser
  try {
    const options = engine === 'chromium' ? { args: ['--enable-unsafe-swiftshader', '--enable-unsafe-webgpu', '--use-angle=swiftshader'] } : {}
    browser = await ({chromium,firefox,webkit})[engine].launch(options)
    const page = await browser.newPage({viewport:{width:1080,height:720}})
    await page.addInitScript(() => {
      const proto = globalThis.WebGL2RenderingContext?.prototype
      if (!proto) return
      const draw = proto.drawElementsInstanced
      globalThis.largestBatch = 0
      proto.drawElementsInstanced = function(...args) {
        globalThis.largestBatch = Math.max(globalThis.largestBatch, args[4])
        return draw.apply(this, args)
      }
    })
    const errors = []
    page.on('pageerror', err => { console.error(err.message); errors.push(err.message) })
    page.on('console', msg => {if(msg.type() !== 'warning')console.log(msg.text().slice(0,200))})
    const url = 'http://127.0.0.1:' + server.address().port + '/?renderer=' + renderer
    const prefix = engine + '-' + renderer
    await page.goto(url)
    const ready = () => page.waitForFunction(() => document.querySelector('#fps').textContent.includes('fps'),null,{timeout:45000})
    await ready()
    console.log('Active renderer',await page.getAttribute('body','data-renderer'))
    const screenshot = name => page.screenshot({path:join(root, '..', prefix+'-'+name+'.png')})
    await screenshot('radio')
    const canvas = page.locator('canvas')
    const box = await canvas.boundingBox()
    const x = box.x + box.width/2, y = box.y + box.height/2
    const picture = () => page.screenshot({clip:box})
    const before = await picture()
    await page.mouse.click(x,y)
    await page.waitForTimeout(200)
    assert.notEqual(await page.locator('#selection').textContent(),'Select a part')
    await page.mouse.move(x,y)
    await page.mouse.down()
    await page.mouse.move(x+115,y+40,{steps:8})
    await page.mouse.up()
    await page.mouse.wheel(0,120)
    await page.waitForTimeout(350)
    assert(!before.equals(await picture()),'Orbit or zoom should change the frame')
    await page.click('#reset')
    await page.click('#spin')
    await page.waitForTimeout(150)
    await page.click('#spin')
    for (const name of ['columns','grid','knot','vases']) {
      await page.selectOption('#scene',name)
      await page.waitForTimeout(250)
      if (name === 'columns' && await page.getAttribute('body','data-renderer') === 'webgl') {
        await page.waitForFunction(() => globalThis.largestBatch === 2304)
      }
      await screenshot(name)
      console.log(name, await page.locator('#status').textContent())
    }
    await page.locator('#paint').evaluate(el => { el.value = '#a10655'; el.dispatchEvent(new Event('input')) })
    const download = page.waitForEvent('download')
    await page.click('#save')
    exported = await readFile(await (await download).path())
    assert.equal(exported.toString('ascii',0,4),'glTF')
    await writeFile(join(root,'..',prefix+'-vases.glb'),exported)
    await page.setInputFiles('#file',{name:'roundtrip.glb',mimeType:'model/gltf-binary',buffer:exported})
    await page.waitForFunction(() => document.querySelector('#imported').textContent==='roundtrip.glb')
    assert.equal(await page.inputValue('#paint'),'#a10655')
    await page.setViewportSize({width:390,height:780})
    await page.waitForTimeout(400)
    await screenshot('mobile')
    await page.goto(url + '&model=sample.glb&hdr=studio.hdr')
    await ready()
    assert.equal(await page.inputValue('#paint'),'#a10655')
    await screenshot('hdr')
    const active = await page.getAttribute('body','data-renderer')
    await page.goto(require('node:url').pathToFileURL(join(root,'Trogon-Viewer.html')).href)
    await ready()
    assert.equal(await page.getAttribute('body','data-renderer'),'webgl')
    assert.deepEqual(errors,[])
    console.log(prefix, 'passed with', active, 'and offline viewer passed')
  } finally {
    if (browser) await browser.close()
    server.close()
  }
}
run().catch(err => { console.error(err);process.exitCode=1 })
