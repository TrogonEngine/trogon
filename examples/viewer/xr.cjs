// Install iwer, @iwer/sem, esbuild and Playwright for this test only.
// Run: node examples/viewer/xr.cjs <web build>
const {chromium}=require('playwright')
const {build}=require('esbuild')
const assert=require('node:assert/strict')
const {readFile,writeFile}=require('node:fs/promises')
const {join,dirname}=require('node:path')
const root=process.argv[2]
const hardware=process.env.VIEWER_HARDWARE==='1'
const prefix=hardware?'hardware-xr':'xr'
const out=name=>join(root,'..',prefix+'-'+name)
const setup=`
import {XRDevice, metaQuest3} from 'iwer'
import {SyntheticEnvironmentModule} from '@iwer/sem'
const device=window.device=new XRDevice(metaQuest3,{stereoEnabled:true})
device.installRuntime({forceInstall:true})
device.position.set(0,1.6,0)
device.controllers.right.position.set(0,1.47,-.2)
device.controllers.right.quaternion.set(0,0,0,1)
device.controllers.left.position.set(-.4,1.3,-.2)
device.installSEM(SyntheticEnvironmentModule)
window.room=device.sem.loadDefaultEnvironment('living_room')
`
// IWER supplies tracked views. Inject controlled depth maps into those
// views and read pixels from the real WebGL eye targets.
async function depthProbe() {
  const gl=document.querySelector('#view').getContext('webgl2')
  const original=navigator.xr.requestSession
  const prevBinding=window.XRWebGLBinding
  const getInfo=XRFrame.prototype.getDepthInformation
  const id=new Float32Array([1,0,0,0,0,1,0,0,0,0,1,0,0,0,0,1])
  let kind,format,mode,texture,active,requested
  const read=view=>{
    if(mode==='missing') return null
    if(mode==='blocked') throw new DOMException('No data','NotSupportedError')
    const array=kind==='array'||kind==='projected'
    const info={width:5,height:4,rawValueToMeters:.001,normDepthBufferFromNormView:{matrix:id}}
    const left=view.eye==='left'
    if(kind!=='cpu') {
      if (kind==='projected') {
        info.depthNear=.1
        info.depthFar=100
      }
      return {...info,texture,textureType:array?'texture-array':'texture',
        imageIndex:array?(left?1:0):null}
    }
    const data=format==='float32'?new Float32Array(20):new Uint16Array(20)
    if(mode==='split') {
      // The transform maps the right half of each view onto the
      // leftmost two columns of a five-texel-wide sensor.
      for(let i=0;i<20;i++) data[i]=i%5<2 ? 450 : 4200
      const transform=new Float32Array(id)
      transform[0]=-1
      transform[12]=.9
      info.normDepthBufferFromNormView={matrix:transform}
    } else if(mode==='top') {
      data.fill(450,0,10)
    } else if(mode==='near') data.fill(left?450:4200)
    else if(mode==='swap') data.fill(left?4200:450)
    else if(mode==='bad') return {...info,data:new ArrayBuffer(2)}
    return {...info,data:data.buffer}
  }
  XRFrame.prototype.getDepthInformation=read
  window.XRWebGLBinding=class {getDepthInformation(view){return read(view)}}
  navigator.xr.requestSession=async function(name,init) {
    requested=init.optionalFeatures.includes('depth-sensing') && init.depthSensing.matchDepthView &&
      init.depthSensing.usagePreference.includes(kind==='cpu'?'cpu-optimized':'gpu-optimized') &&
      init.depthSensing.dataFormatPreference.includes(format)
    const session=await original.call(this,name,{optionalFeatures:['local-floor']})
    Object.defineProperties(session,{
      enabledFeatures:{value:['local-floor','depth-sensing']},
      depthDataFormat:{value:format},
      depthUsage:{value:kind==='cpu'?'cpu-optimized':'gpu-optimized'},
      depthActive:{get:()=>active},
    })
    return session
  }
  window.beginDepth=async (source,encoding,bloom)=>{
    kind=source
    format=encoding
    mode='near'
    active=true
    device.position.set(0,0,2)
    trogon.render({...sample,bloom})
    if(kind!=='cpu'){
      const array=kind==='array'||kind==='projected', fp=format==='float32', packed=format==='luminance-alpha'
      const target=array?gl.TEXTURE_2D_ARRAY:gl.TEXTURE_2D
      texture=gl.createTexture()
      gl.activeTexture(gl.TEXTURE0)
      gl.bindTexture(target,texture)
      const data=fp?new Float32Array(array?40:20):new Uint16Array(array?40:20)
      data.fill(450)
      if(array) data.fill(4200,0,20)
      if(kind==='projected') {
        for(let i=0;i<data.length;i++) data[i]=(1-100/data[i])/(1-.1/100)
      }
      gl.pixelStorei(gl.UNPACK_ALIGNMENT,1)
      if(packed){
        const bytes=new Uint8Array(4*data.length)
        data.forEach((d,i)=>{bytes[4*i]=d&255;bytes[4*i+3]=d>>8})
        gl.texImage2D(target,0,gl.RGBA8,5,4,0,gl.RGBA,gl.UNSIGNED_BYTE,bytes)
      }else{
        const args=[0,fp?gl.R32F:gl.R16UI,5,4]
        const tail=[0,fp?gl.RED:gl.RED_INTEGER,fp?gl.FLOAT:gl.UNSIGNED_SHORT,data]
        if(array) gl.texImage3D(target,...args,2,...tail)
        else gl.texImage2D(target,...args,...tail)
      }
      gl.pixelStorei(gl.UNPACK_ALIGNMENT,4)
      gl.bindTexture(target,null)
    }
    await xr.start('immersive-ar',{pointers:false,size:0,depthSensing:true})
    if (!requested || !xr.depthSensing) throw Error('Depth not enabled')
    await waitFrames()
  }
  window.changeDepth=async value=>{
    active=value!=='inactive'
    mode=value
    await waitFrames(1)
  }
  window.endDepth=async()=>{
    await xr.end()
    if (xr.depthSensing) throw Error('Depth survived session end')
    if (texture) {
      if (!gl.isTexture(texture)) throw Error('Deleted an external texture')
      gl.deleteTexture(texture)
      texture=null
    }
  }
  window.restoreDepth=()=>{
    device.position.set(0,1.6,0)
    navigator.xr.requestSession=original
    if(prevBinding) window.XRWebGLBinding=prevBinding
    else delete window.XRWebGLBinding
    if(getInfo) XRFrame.prototype.getDepthInformation=getInfo
    else delete XRFrame.prototype.getDepthInformation
  }
}

async function run(){
  const bundle=await build({stdin:{contents:setup,resolveDir:process.cwd()},write:false,
    nodePaths:[dirname(dirname(dirname(require.resolve('iwer'))))],bundle:true,minify:true,logLevel:'silent'})
  const browser=await chromium.launch({args:hardware?
    ['--enable-features=Vulkan','--use-angle=vulkan','--disable-vulkan-surface']:
    ['--enable-unsafe-swiftshader','--use-angle=swiftshader']})
  try {
    const page=await browser.newPage({viewport:{width:1024,height:640}})
    page.setDefaultTimeout(15000)
    const errors=[]
    page.on('pageerror',e=>{errors.push(e.message);console.error(e.stack)})
    page.on('console',m=>{
      if(m.type()==='error'||/INVALID_(VALUE|ENUM|OPERATION)/.test(m.text()))errors.push(m.text())
      if(['warning','error'].includes(m.type()))console.error(m.text().slice(0,250))
    })
    const server=require('node:http').createServer(async (req,res)=>{
      const file=new URL(req.url,'http://localhost').pathname.slice(1)||'index.html'
      if(file==='emulator.js')return res.writeHead(200,{'Content-Type':'text/javascript'}).end(bundle.outputFiles[0].contents)
      if(!['webxr.js','index.html','gallery.js','wasm_exec.js','viewer.wasm.gz','viewer.wasm'].includes(file)) return res.writeHead(404).end()
      let body=await readFile(join(root,file))
      if(file==='index.html')body=body.toString().replace('<script src="webxr.js">','<script src="emulator.js"></script><script src="webxr.js">')
      res.writeHead(200,{'Content-Type':file.endsWith('.js')?'text/javascript':file.endsWith('.html')?'text/html':'application/wasm'}).end(body)
    })
    await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve))
    server.unref()
    await page.goto('http://127.0.0.1:'+server.address().port+'/')
    console.error('Emulator loaded')
    await page.waitForFunction(()=>window.trogon?.stats().Frames>0)
    await page.evaluate(async()=>{
      await room
      window.states=[]
      window.inputs=[]
      window.placements=[]
      window.viewCount=0
      window.xr=trogon.xr
      xr.addEventListener('error',e=>console.error(e.detail.stack))
      xr.addEventListener('statechange',e=>states.push(e.detail))
      xr.addEventListener('input',({detail:d})=>inputs.push({type:d.type,hand:d.source.handedness,pinch:!!d.source.hand,hit:d.hit?.name,indices:d.hit?.indices,barycentric:d.hit?.barycentric,ray:!!d.ray,grip:!!d.grip}))
      xr.addEventListener('placement',e=>placements.push(e.detail))
      xr.addEventListener('frame',e=>{viewCount++})
      window.waitFrames=(n=3)=>new Promise(resolve=>{
        function f(){if(--n<=0){xr.removeEventListener('frame',f);resolve()}}
        xr.addEventListener('frame',f)
      })
      window.capture=()=>new Promise(resolve=>{
        xr.addEventListener('frame',({detail:d})=>{
          const gl=document.querySelector('#view').getContext('webgl2')
          const w=d.layer.framebufferWidth, h=d.layer.framebufferHeight
          const data=new Uint8ClampedArray(w*h*4)
          gl.bindFramebuffer(gl.FRAMEBUFFER,d.layer.framebuffer)
          gl.readPixels(0,0,w,h,gl.RGBA,gl.UNSIGNED_BYTE,new Uint8Array(data.buffer))
          gl.bindFramebuffer(gl.FRAMEBUFFER,null)
          const canvas=document.createElement('canvas')
          canvas.width=w;canvas.height=h
          const ctx=canvas.getContext('2d')
          ctx.putImageData(new ImageData(data,w,h),0,0)
          ctx.translate(0,h);ctx.scale(1,-1);ctx.drawImage(canvas,0,0)
          const eyes=[]
          for(const view of d.pose.views){
            const {x,y,width,height}=d.layer.getViewport(view)
            if(!width||!height)continue
            let red=0,cx=0,cy=0,clear=0,solid=0
            for(let v=y;v<y+height;v++)for(let u=x;u<x+width;u++){
              const i=4*(v*w+u)
              if(data[i]>90&&data[i]>data[i+1]*1.45&&data[i]>data[i+2]*1.45){red++;cx+=u-x;cy+=v-y}
              if(data[i+3]===0)clear++
              else if(data[i+3]===255)solid++
            }
            eyes.push({eye:view.eye,x,y,width,height,red,cx:red?cx/red:0,cy:red?cy/red:0,clear,solid})
          }
          resolve({eyes,stats:trogon.stats(),image:canvas.toDataURL().split(',')[1]})
        },{once:true})
      })
      window.sample={name:'Target',bloom:.12,meshes:[{name:'Coral',kind:'box',color:'#ff260b'}]}
      trogon.render(sample)
    })
    const result=await page.evaluate(async()=>{
      const gl=document.querySelector('#view').getContext('webgl2')
      const ext=gl.getExtension('WEBGL_debug_renderer_info')
      return {renderer:gl.getParameter(ext.UNMASKED_RENDERER_WEBGL),vrAvailable:await xr.supported('immersive-vr'),arAvailable:await xr.supported('immersive-ar')}
    })
    if(hardware)assert.match(result.renderer,/NVIDIA/)
    assert(result.vrAvailable && result.arAvailable)
    const capture=async key=>{
      const data=await page.evaluate(()=>capture())
      await writeFile(out(key+'.png'),Buffer.from(data.image,'base64'))
      delete data.image
      result[key]=data
      console.error('Checked',key,data.stats.Draws,'draw calls')
      return data
    }
    const press=async (name,value)=>page.evaluate(async([name,value])=>{
      device.controllers.right.updateButtonValue(name,value)
      await waitFrames()
    },[name,value])
    await page.click('#xrVR')
    await page.waitForFunction(()=>viewCount>=3)
    const stereo=await capture('vr')
    result.exclusive=await page.evaluate(async()=>{
      try{await xr.start('immersive-vr');return false}
      catch{return xr.state==='presenting'}
    })
    assert(result.exclusive)
    result.hidden=await page.evaluate(async()=>{
      device.updateVisibilityState('hidden')
      const sleep=ms=>new Promise(r=>setTimeout(r,ms))
      await sleep(250)
      const n=viewCount
      await sleep(180)
      const paused=viewCount===n
      device.updateVisibilityState('visible')
      await waitFrames()
      return {paused,resumed:viewCount>n}
    })
    assert.deepEqual(result.hidden,{paused:true,resumed:true})
    await press('trigger',1)
    await press('trigger',0)
    assert.equal(await page.textContent('#selection'),'Coral')
    await press('squeeze',1)
    await page.evaluate(async()=>{device.controllers.right.position.x+=.26;await waitFrames()})
    await press('squeeze',0)
    await capture('moved')
    await page.evaluate(async()=>{xr.recenter();await waitFrames()})
    await capture('centered')
    await page.evaluate(async()=>{device.position.x+=.3;await waitFrames()})
    await capture('head')
    await page.evaluate(async()=>{
      device.position.x=0
      device.primaryInputMode='hand'
      for(const side of ['left','right']){
        const hand=device.hands[side]
        hand.position.set(side==='left'?-.2:.2,1.43,-.48)
        hand.quaternion.set(0,0,0,1)
      }
      await waitFrames(5)
    })
    await capture('hands')
    await page.evaluate(async()=>{trogon.example('robot');await waitFrames(4)})
    result.robotStart=await page.evaluate(()=>Number(document.querySelector('#seek').value))
    await capture('robot')
    await page.evaluate(async()=>{await waitFrames(4)})
    result.robotEnd=await page.evaluate(()=>Number(document.querySelector('#seek').value))
    assert.notEqual(result.robotStart,result.robotEnd)
    await page.evaluate(async()=>{trogon.render(sample);await waitFrames(3)})
    await page.evaluate(async()=>{
      device.hands.right.updatePinchValue(1)
      await waitFrames()
      device.hands.right.updatePinchValue(0)
      await waitFrames()
      await xr.end()
      device.primaryInputMode='controller'
    })
    await page.waitForFunction(()=>xr.state==='idle')
    await page.evaluate(async()=>{
      device.stereoEnabled=false
      device.quaternion.set(Math.sin(-.35),0,0,Math.cos(-.35))
      await xr.start('immersive-ar',{pointers:false})
      await waitFrames(6)
    })
    await capture('ar')
    await press('trigger',1)
    await press('trigger',0)
    result.placed=await page.evaluate(()=>xr.placed)
    const anchored=await capture('anchor')
    const saved=await page.evaluate(async()=>{
      await waitFrames()
      if(!xr.canSaveAnchor || document.querySelector('#xrSave').hidden)
        throw Error('Missing anchor. State '+xr.anchorState+' features '+xr.session.enabledFeatures)
      if(xr.persistentAnchors.length) throw Error('Placement was saved automatically')
      document.querySelector('#xrSave').click()
      await waitFrames()
      const id=xr.anchorHandle
      if(!id || (await xr.saveAnchor())!==id || xr.persistentAnchors.length!==1)
        throw Error('Save did not return a stable handle')
      window.savedPlace=id
      const original=XRFrame.prototype.getPose
      const {anchorSpace}=await xr.session.restorePersistentAnchor(id)
      window.anchorMode='normal'
      XRFrame.prototype.getPose=function(space,base) {
        const pose=original.call(this,space,base)
        if(space!==anchorSpace || anchorMode==='normal') return pose
        if(anchorMode==='lost') return null
        const matrix=new Float32Array(pose.transform.matrix)
        matrix[12]+=.28
        return {transform:{matrix}}
      }
      window.restorePose=()=>{XRFrame.prototype.getPose=original}
      xr.referenceSpace.dispatchEvent(new Event('reset'))
      await waitFrames()
      return xr.anchorState
    })
    assert.equal(saved,'tracking')
    await page.evaluate(async()=>{window.anchorMode='shift';await waitFrames()})
    const corrected=await capture('anchor-shift')
    assert(corrected.eyes[0].cx>anchored.eyes[0].cx+15,JSON.stringify(corrected))
    await page.evaluate(async()=>{window.anchorMode='lost';await waitFrames()})
    const lost=await capture('anchor-lost')
    assert.equal(lost.eyes[0].red,0)
    assert.equal(lost.eyes[0].clear,lost.eyes[0].width*lost.eyes[0].height)
    assert.equal(await page.evaluate(()=>xr.anchorState),'lost')
    await page.evaluate(async()=>{restorePose();await waitFrames()})
    const resumed=await capture('anchor-resumed')
    assert.equal(anchored.eyes[0].red,resumed.eyes[0].red)
    await page.evaluate(()=>xr.session.end())
    await page.waitForFunction(()=>xr.state==='idle')
    result.anchors=await page.evaluate(async()=>{
      if (xr.anchorHandle || xr.persistentAnchors.length) throw Error('Handle leaked across sessions')
      await xr.start('immersive-ar',{pointers:false})
      await waitFrames()
      const ids=xr.persistentAnchors
      if(!ids.includes(savedPlace)) throw Error('Saved place not recovered')
      const button=document.querySelector('#xrRestore')
      if(button.hidden || button.disabled) throw Error('Missing restore button')
      button.click()
      await waitFrames(5)
      return {tracked:xr.anchorState==='tracking',same:xr.anchorHandle===savedPlace,placed:xr.placed,
        saved:ids.length}
    })
    assert.deepEqual(result.anchors,{tracked:true,same:true,placed:true,saved:1})
    const restoredAnchor=await capture('anchor-restored')
    for (const k of ['red','cx','cy']) assert(Math.abs(anchored.eyes[0][k]-restoredAnchor.eyes[0][k])<1)
    result.anchors.cancelled=await page.evaluate(async()=>{
      const session=xr.session
      const restore=session.restorePersistentAnchor
      let finish
      const late=new Promise(resolve=>{finish=resolve})
      session.restorePersistentAnchor=()=>late
      xr.recenter()
      const pending=xr.restoreAnchor(savedPlace).catch(e=>e.name)
      xr.recenter()
      const cancelled=await pending
      finish({})
      await waitFrames()
      if (cancelled!=='AbortError' || xr.placed || xr.anchorState!=='none') return false
      session.restorePersistentAnchor=restore
      await xr.restoreAnchor(savedPlace)
      await waitFrames()
      return xr.placed && xr.anchorState==='tracking'
    })
    assert(result.anchors.cancelled)
    result.anchors.removed=await page.evaluate(async()=>{
      const button=document.querySelector('#xrForget')
      button.click()
      if (xr.persistentAnchors.length!==1 || !button.hasAttribute('data-confirm')) throw Error('Missing confirmation')
      button.click()
      await waitFrames()
      let missing=false
      try { await xr.restoreAnchor(savedPlace) } catch (e) { missing=e.name==='NotFoundError' }
      return missing && xr.persistentAnchors.length===0 && !xr.placed && !xr.anchorHandle
    })
    assert(result.anchors.removed)
    // Delayed creation after recenter must release the obsolete transient
    // anchor. A device error should still leave the fixed placement usable.
    await page.evaluate(()=>{
      window.originalCreate=XRFrame.prototype.createAnchor
      XRFrame.prototype.createAnchor=()=>new Promise(resolve=>{window.finishCreate=resolve})
    })
    await press('trigger',1)
    await press('trigger',0)
    result.anchors.discarded=await page.evaluate(async()=>{
      let released=false
      xr.recenter()
      finishCreate({delete(){released=true}})
      await waitFrames()
      XRFrame.prototype.createAnchor=()=>Promise.reject(new DOMException('Tracking unavailable','OperationError'))
      return released && !xr.placed && !xr.canSaveAnchor
    })
    assert(result.anchors.discarded)
    await press('trigger',1)
    await press('trigger',0)
    result.anchors.fixed=await page.evaluate(async()=>{
      XRFrame.prototype.createAnchor=originalCreate
      const view=await capture()
      return xr.placed && xr.anchorState==='failed' && !xr.canSaveAnchor && view.eyes[0].red>1000
    })
    assert(result.anchors.fixed)
    await page.evaluate(()=>xr.end())
    await page.waitForFunction(()=>xr.state==='idle')
    Object.assign(result,await page.evaluate(()=>({states,inputs,placements,viewCount})))
    assert.equal(result.placed,true)
    assert(result.placements.some(p=>p.surface&&p.placed))
    assert.equal(result.ar.eyes.length,1)
    assert(result.ar.eyes[0].clear>500000 && result.ar.eyes[0].red>1000)
    assert.equal(stereo.eyes.length,2)
    assert.equal(stereo.stats.ShadowDraws,1)
    assert(stereo.eyes[0].cx>stereo.eyes[1].cx+5)
    for (let i=0;i<2;i++){
      const eye=stereo.eyes[i]
      assert(eye.red>10000 && eye.clear===0)
      assert(result.moved.eyes[i].cx>eye.cx+35)
      assert(Math.abs(result.centered.eyes[i].cx-eye.cx)<2)
      assert(result.head.eyes[i].cx<eye.cx-35)
    }
    const coral=result.inputs.find(d=>d.type==='select'&&d.hit==='Coral'&&d.hand==='right'&&d.ray&&d.grip)
    assert(coral)
    assert.equal(coral.indices.length,3)
    assert(coral.indices.every(Number.isInteger))
    assert(Math.abs(coral.barycentric.reduce((sum,v)=>sum+v,0)-1)<1e-5)
    assert(result.inputs.some(d=>d.type==='select'&&d.pinch))
    assert(result.hands.stats.Instances>90)
    // Use a real WebGL framebuffer with unused margins and different eye
    // heights. IWER normally assigns the default canvas framebuffer.
    await page.evaluate(async()=>{
      device.position.set(0,1.6,0)
      device.quaternion.set(0,0,0,1)
      device.stereoEnabled=true
      window.originalLayer=window.XRWebGLLayer
      window.XRWebGLLayer=class extends originalLayer {
        constructor(session,gl,init){
          super(session,gl,init)
          this.fbo=gl.createFramebuffer()
          gl.bindFramebuffer(gl.FRAMEBUFFER,this.fbo)
          this.buffers=[]
          for (const [type,slot] of [[gl.RGBA8,gl.COLOR_ATTACHMENT0],[gl.DEPTH_COMPONENT24,gl.DEPTH_ATTACHMENT]]){
            const buffer=gl.createRenderbuffer()
            this.buffers.push(buffer)
            gl.bindRenderbuffer(gl.RENDERBUFFER,buffer)
            gl.renderbufferStorage(gl.RENDERBUFFER,type,this.framebufferWidth,this.framebufferHeight)
            gl.framebufferRenderbuffer(gl.FRAMEBUFFER,slot,gl.RENDERBUFFER,buffer)
          }
          if (gl.checkFramebufferStatus(gl.FRAMEBUFFER)!==gl.FRAMEBUFFER_COMPLETE)throw Error('Missing framebuffer')
          gl.bindFramebuffer(gl.FRAMEBUFFER,null)
          session.addEventListener('end',()=>{
            gl.deleteFramebuffer(this.fbo)
            for(const item of this.buffers)gl.deleteRenderbuffer(item)
          },{once:true})
        }
        get framebuffer(){return this.fbo}
        get framebufferWidth(){return 800}
        get framebufferHeight(){return 380}
        getViewport(view){
          return view.eye==='left'?{x:50,y:20,width:300,height:320}:{x:431,y:60,width:300,height:280}
        }
      }
      await xr.start('immersive-vr',{pointers:false})
      await waitFrames()
    })
    for(const key of ['offset','direct']){
      const data=await capture(key)
      assert.equal(data.eyes.length,2)
      assert(data.eyes.every(e=>e.red>2000&&Math.abs(e.cx-e.width/2)<30))
      if (key==='offset') await page.evaluate(async()=>{trogon.render({...sample,bloom:0});await waitFrames()})
    }
    assert.equal(result.offset.stats.Draws,5)
    assert.equal(result.direct.stats.Draws,3)
    await page.evaluate(()=>xr.end())
    await page.evaluate(depthProbe)
    await page.evaluate(()=>beginDepth('cpu','unsigned-short',0))
    const depth=await capture('depth')
    assert.equal(depth.eyes.length,2)
    assert(depth.eyes[0].red===0 && depth.eyes[1].red>1500,JSON.stringify(depth))
    assert.equal(depth.eyes[0].clear,depth.eyes[0].width*depth.eyes[0].height)
    assert.equal(depth.stats.Draws,5)
    await page.evaluate(()=>changeDepth('swap'))
    const swap=await capture('depth-swap')
    assert(swap.eyes[0].red>1500 && swap.eyes[1].red===0)
    await page.evaluate(()=>changeDepth('split'))
    const split=await capture('depth-split')
    assert(split.eyes.every(e=>e.red>500 && e.cx<e.width/2-8))
    await page.evaluate(()=>changeDepth('top'))
    const top=await capture('depth-top')
    assert(top.eyes.every(e=>e.red>500 && e.cy<e.height/2-8))
    for (const mode of ['zero','missing','blocked','inactive','bad']) {
      await page.evaluate(value=>changeDepth(value),mode)
      const frame=await capture('depth-'+mode)
      assert(frame.eyes.every(e=>e.red>1500),mode)
      assert.equal(frame.stats.Draws,mode==='zero'?5:3)
      assert.equal(frame.stats.UploadBytes,mode==='zero'?80:0)
    }
    await page.evaluate(()=>endDepth())
    for(const [source,encoding] of [['cpu','float32'],['cpu','luminance-alpha'],['array','float32'],
        ['array','unsigned-short'],['projected','float32'],['texture','luminance-alpha'],['texture','float32']]){
      await page.evaluate(([k,f])=>beginDepth(k,f,.12),[source,encoding])
      const d=await capture('depth-'+source+'-'+encoding)
      assert.equal(d.stats.Draws,7)
      assert.equal(d.stats.UploadBytes,source==='cpu'?(encoding==='float32'?160:80):0)
      assert.equal(d.eyes[0].red,0)
      if (source==='texture') assert.equal(d.eyes[1].red,0)
      else assert(d.eyes[1].red>1500)
      await page.evaluate(()=>endDepth())
    }
    await page.evaluate(()=>{
      restoreDepth()
      window.XRWebGLLayer=originalLayer
    })
    // Exercise IWER's negotiated sensor and living room, separately
    // from the synthetic depth values used for exact pixel checks.
    result.sensor=await page.evaluate(async()=>{
      device.stereoEnabled=true
      await xr.start('immersive-ar',{pointers:false,depthSensing:true})
      await waitFrames()
      const {depthUsage,depthDataFormat}=xr.session
      return {enabled:xr.depthSensing,depthUsage,depthDataFormat}
    })
    assert(result.sensor.enabled)
    const room=await capture('depth-room')
    assert.equal(room.stats.Draws,9)
    assert(room.eyes.every(e=>e.red>1000))
    await page.evaluate(()=>xr.end())
    result.fallback=await page.evaluate(async()=>{
      // Simulate a device with local tracking and without hit testing.
      const proto=XRSession.prototype, original=proto.requestReferenceSpace
      const source=proto.requestHitTestSource
      const request=navigator.xr.requestSession
      navigator.xr.requestSession=function(mode,init){
        // Device declines optional depth. Keep the other requests.
        const optionalFeatures=init.optionalFeatures.filter(f=>f!=='depth-sensing'&&f!=='anchors')
        return request.call(this,mode,{optionalFeatures})
      }
      const referenceSpaces=[]
      proto.requestReferenceSpace=function(kind){
        referenceSpaces.push(kind)
        if(kind==='local-floor')return Promise.reject(new DOMException('No floor','NotSupportedError'))
        return original.call(this,kind)
      }
      proto.requestHitTestSource=undefined
      try {
        device.stereoEnabled=false
        await xr.start('immersive-ar',{pointers:false,depthSensing:true})
        if (xr.depthSensing || xr.canSaveAnchor || xr.persistentAnchors.length)
          throw Error('Unavailable feature reported enabled')
        let unsupported=false
        try { await xr.saveAnchor() } catch(e) { unsupported=e.name==='NotSupportedError' }
        if(!unsupported) throw Error('Unexpected persistence on unsupported session')
        await waitFrames()
        const p=placements.at(-1)
        const data=await capture()
        await xr.end()
        return {referenceSpaces,placement:p,visible:data.eyes[0].red}
      } finally {
        proto.requestReferenceSpace=original
        proto.requestHitTestSource=source
        navigator.xr.requestSession=request
        device.stereoEnabled=true
      }
    })
    assert(result.fallback.referenceSpaces.includes('local') && result.fallback.visible>1000)
    assert.deepEqual(result.fallback.placement,{placed:false,surface:false})
    result.recovery=await page.evaluate(async()=>{
      const original=navigator.xr.requestSession
      const denied=new DOMException('Simulated permission denial','NotAllowedError')
      navigator.xr.requestSession=()=>Promise.reject(denied)
      let refused=false, cancelled=false, closed=false
      try {await xr.start('immersive-vr')} catch(e){refused=e.name==='NotAllowedError'}
      let accept
      navigator.xr.requestSession=()=>new Promise(resolve=>{accept=resolve})
      const pending=xr.start('immersive-vr')
      await xr.end()
      accept({end:async()=>{closed=true}})
      try { await pending } catch(e){cancelled=e.name==='AbortError'}
      navigator.xr.requestSession=original
      return {refused,cancelled,closed,state:xr.state}
    })
    assert.deepEqual(result.recovery,{refused:true,cancelled:true,closed:true,state:'idle'})
    await page.setInputFiles('#file',join(__dirname,'../../graphics/scene3d/testdata/orrery.usdz'))
    await page.waitForFunction(()=>document.querySelector('#imported').textContent==='orrery.usdz')
    await page.evaluate(async()=>{
      await xr.start('immersive-vr',{pointers:false})
      await waitFrames(4)
    })
    const orbit=await capture('orbit')
    assert.equal(orbit.stats.Triangles,7808)
    const lastImmersiveFrame=await page.evaluate(async()=>{
      const last=trogon.stats().Frames
      await xr.end()
      return last
    })
    await page.waitForFunction(last=>trogon.stats().Frames>last && xr.state==='idle' && trogon.stats().Draws===28,lastImmersiveFrame)
    result.restored=await page.evaluate(()=>({desktop:trogon.stats(),state:xr.state,
      events:states,renderedFrames:viewCount,canvasParent:document.querySelector('#view').parentElement.tagName}))
    assert.equal(result.restored.canvasParent,'MAIN')
    assert.equal(result.restored.state,'idle')
    assert.equal(result.restored.desktop.Triangles,7808)
    assert.equal(result.restored.desktop.Draws,28)
    console.error('Checking context recovery')
    result.contextRestored=await page.evaluate(async()=>{
      const canvas=document.querySelector('#view')
      const gl=canvas.getContext('webgl2')
      const loss=gl.getExtension('WEBGL_lose_context')
      if(!loss) return false
      const recovered=new Promise((resolve,reject)=>{
        canvas.addEventListener('webglcontextrestored',resolve,{once:true})
        setTimeout(()=>reject(Error('Context restoration timed out. Viewer status '+document.querySelector('#status').textContent)),7000)
      })
      canvas.addEventListener('webglcontextlost',()=>setTimeout(()=>loss.restoreContext(),100),{once:true})
      loss.loseContext()
      await recovered
      const frame=trogon.stats().Frames
      await new Promise((resolve,reject)=>{
        setTimeout(()=>reject(Error('No desktop frame after context restoration')),7000)
        function tick(){if(trogon.stats().Frames>frame)resolve();else requestAnimationFrame(tick)}
        requestAnimationFrame(tick)
      })
      return trogon.stats().Triangles===7808 && gl.getError()===gl.NO_ERROR
    })
    assert(result.contextRestored)
    assert.deepEqual(errors,[])
    await page.screenshot({path:out('restored.png')})
    console.log(JSON.stringify(result,null,2))
  } finally {await browser.close()}
}
run().catch(e=>{console.error(e);process.exitCode=1})
