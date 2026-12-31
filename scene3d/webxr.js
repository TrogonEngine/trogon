// Browser adapter for scene3d's WebGL renderer. Load it alongside wasm_exec.js.
// A session is only requested by start(), directly from a user gesture.
class TrogonXR extends EventTarget {
  constructor(canvas, overlay=null) {
    super()
    this.canvas=canvas
    this.overlay=overlay
    this.current=null
  }
  get session() { return this.current?.session || null }
  get mode() { return this.current?.mode || null }
  get referenceSpace() { return this.current?.space || null }
  get layer() { return this.current?.layer || null }
  get state() { return this.current?.state || 'idle' }
  get depthSensing() { return !!this.current?.depth && !this.current.depth.failed }
  get anchorState() { return this.current?.anchors?.state || 'none' }
  get anchorHandle() { return this.current?.anchors?.handle || null }
  get persistentAnchors() { return this.current?.anchors?.handles || [] }
  get canSaveAnchor() { return !!this.current?.anchors?.canSave }
  activeAnchors() {
    if (this.state!=='presenting' || !this.current.anchors)
      throw new DOMException('This session does not support anchors','NotSupportedError')
    return this.current.anchors
  }
  async saveAnchor() { return this.activeAnchors().save() }
  async restoreAnchor(handle) { return this.activeAnchors().restore(handle) }
  async deleteAnchor(handle) { return this.activeAnchors().remove(handle) }
  get placed() { return this.current?.placed || false }
  emit(type, detail) { this.dispatchEvent(new CustomEvent(type,{detail})) }

  async supported(mode) {
    if (!['immersive-vr','immersive-ar'].includes(mode) ||
        !window.isSecureContext || !navigator.xr || !window.XRWebGLLayer ||
        !this.canvas.trogonXR) return false
    try { return await navigator.xr.isSessionSupported(mode) }
    catch { return false }
  }

  async start(mode, options={}) {
    if (this.current) throw Error('An XR session is already starting or active')
    if (!['immersive-vr','immersive-ar'].includes(mode)) throw TypeError('Unknown XR mode')
    if (!window.isSecureContext || !navigator.xr || !window.XRWebGLLayer)
      throw Error('WebXR requires a compatible browser on HTTPS or localhost')
    if (!this.canvas.trogonXR) throw Error('Start the WebGL viewer before entering XR')
    const ar=mode==='immersive-ar'
    const {size=ar ? .55 : 1.3, framebufferScaleFactor=1, referenceSpace='local-floor', pointers=true, hands=!ar}=options
    if (!(Number.isFinite(size) && size>=0 && size<=10000)) throw RangeError('Invalid model size')
    if (!(Number.isFinite(framebufferScaleFactor) && framebufferScaleFactor>0 && framebufferScaleFactor<=2))
      throw RangeError('Invalid framebuffer scale')
    if (!['local','local-floor','bounded-floor','unbounded'].includes(referenceSpace))
      throw RangeError('Unsupported reference space')
    const init={optionalFeatures:['local-floor','hand-tracking']}
    if (referenceSpace!=='local' && referenceSpace!=='local-floor') init.requiredFeatures=[referenceSpace]
    if (ar && size) {
      init.optionalFeatures.push('hit-test')
      if (options.anchors!==false) init.optionalFeatures.push('anchors')
    }
    if (ar && options.depthSensing) {
      init.optionalFeatures.push('depth-sensing')
      const gpu=typeof window.XRWebGLBinding?.prototype.getDepthInformation==='function'
      init.depthSensing={usagePreference:gpu?['gpu-optimized','cpu-optimized']:['cpu-optimized'],
        dataFormatPreference:['float32','unsigned-short','luminance-alpha'],matchDepthView:true}
    }
    if (ar && this.overlay) {
      init.optionalFeatures.push('dom-overlay')
      init.domOverlay={root:this.overlay}
    }
    const run={mode,ar,size,pointers,hands,placed:!ar||!size,surface:false,state:'starting',listeners:[]}
    this.current=run
    this.emit('statechange',run.state)
    const guard=()=>{
      if (this.current!==run || run.state==='ending') throw new DOMException('Session cancelled','AbortError')
    }
    const listen=(target,name,fn)=>{
      target.addEventListener(name,fn)
      run.listeners.push(()=>target.removeEventListener(name,fn))
    }
    try {
      // Do not await support checks here. requestSession needs transient user activation.
      const session=run.session=await navigator.xr.requestSession(mode,init)
      guard()
      listen(session,'end',()=>this.finish(run))
      const gl=this.canvas.getContext('webgl2')
      if (gl.makeXRCompatible) await gl.makeXRCompatible()
      guard()
      run.layer=new XRWebGLLayer(session,gl,{
        antialias:true,alpha:ar,depth:true,ignoreDepthValues:true,framebufferScaleFactor
      })
      if (init.depthSensing) {
        try { run.depth=new TrogonXRDepth(session,gl) }
        catch { /* Depth sensing is optional. */ }
      }
      session.updateRenderState({baseLayer:run.layer,depthNear:.02,depthFar:1000})
      try { run.space=await session.requestReferenceSpace(referenceSpace) }
      catch (error) {
        if (referenceSpace!=='local-floor') throw error
        guard()
        run.space=await session.requestReferenceSpace('local')
      }
      guard()
      if (ar && size && options.anchors!==false && typeof window.XRFrame?.prototype.createAnchor==='function' &&
          (!session.enabledFeatures || session.enabledFeatures.includes('anchors')))
        run.anchors=new TrogonXRAnchors(this,run)
      listen(run.space,'reset',()=>{
        // A tracked anchor gets its updated pose in the new reference space.
        if (!run.anchors?.current?.anchor && !run.anchors?.restoring) this.recenter()
      })
      if (ar && this.overlay) listen(this.overlay,'beforexrselect',event=>event.preventDefault())
      if (ar && size && session.requestHitTestSource) {
        try {
          const space=await session.requestReferenceSpace('viewer')
          guard()
          const source=await session.requestHitTestSource({space})
          if (this.current!==run) source.cancel()
          else run.source=source
        } catch { /* A fixed-distance preview also works without plane detection. */ }
        guard()
      }
      for (const type of ['selectstart','selectend','select','squeezestart','squeezeend','squeeze']) {
        listen(session,type,event=>this.input(run,event))
      }
      listen(session,'inputsourceschange',event=>{
        if (run.grab && Array.from(event.removed).includes(run.grab)) this.release(run)
      })
      const error=this.canvas.trogonXR({op:'begin',ar,size})
      if (error) throw Error(error)
      run.begun=true
      run.state='presenting'
      run.tick=(time,frame)=>{
        if (this.current!==run || run.state!=='presenting') return
        try {
          if (session.visibilityState!=='hidden') this.draw(run,time,frame)
          if (this.current===run && run.state==='presenting') run.raf=session.requestAnimationFrame(run.tick)
        } catch (err) {
          this.emit('error',err)
          this.end().catch(()=>this.finish(run))
        }
      }
      run.raf=session.requestAnimationFrame(run.tick)
      this.emit('statechange',run.state)
      this.emit('placement',{placed:run.placed,surface:false})
      return session
    } catch (err) {
      if (run.session && !run.stopping) {
        try { await run.session.end() } catch {}
      }
      this.finish(run)
      throw err
    }
  }

  release(run) {
    if (!run.grab) return
    run.grab=null
    this.canvas.trogonXR?.({op:'release'})
    run.anchors?.queue()
  }
  recenter() {
    const run=this.current
    if (run?.state!=='presenting') return
    run.grab=null
    run.anchors?.replace()
    run.placed=!run.ar||!run.size
    run.surface=false
    this.canvas.trogonXR({op:'reset'})
    this.emit('placement',{placed:run.placed,surface:false})
  }
  input(run, event) {
    if (run.state!=='presenting' || this.anchorState==='restoring' || this.anchorState==='lost') return
    const {inputSource:source,frame,type}=event
    const ray=frame.getPose(source.targetRaySpace,run.space)?.transform.matrix
    const grip=source.gripSpace && frame.getPose(source.gripSpace,run.space)?.transform.matrix
    let hit=null
    if (type==='select') {
      const picked=this.canvas.trogonXR({op:'select',ray})
      if (picked==='placed') {
        run.placed=true
        run.anchors?.queue()
        this.emit('placement',{placed:true,surface:run.surface})
      } else if (picked && typeof picked==='object') hit=picked
    } else if (type==='squeezestart' && run.size && !run.grab && (grip||ray)) {
      run.anchors?.replace()
      run.grab=source
      run.placed=true
      this.canvas.trogonXR({op:'grab',grip:grip||ray})
      this.emit('placement',{placed:true,surface:run.surface})
    } else if (type==='squeezeend' && run.grab===source) this.release(run)
    this.emit('input',{type,source,frame,ray,grip,hit})
  }

  draw(run,time,frame) {
    const {layer,space,session}=run
    const pose=frame.getViewerPose(space)
    if (!pose) return
    const views=[]
    for (const eye of pose.views) {
      const viewport=layer.getViewport(eye)
      if (viewport && viewport.width>0 && viewport.height>0)
        views.push({viewport,pose:eye.transform.matrix,projection:eye.projectionMatrix,
          occlude:run.depth ? ()=>run.depth.draw(frame,eye) : null})
    }
    if (!views.length) return
    const rays=[],hands=[]
    let grip=null, surface=null
    for (const source of session.inputSources) {
      const ray=frame.getPose(source.targetRaySpace,space)?.transform.matrix
      if (run.pointers && ray && source.targetRayMode==='tracked-pointer') rays.push(ray)
      if (run.hands && source.hand && frame.getJointPose) {
        // The XRHand iterator follows the standard 25-joint order.
        const joints=new Float32Array(25*4)
        let index=0
        for (const joint of source.hand.values()) {
          const pose=frame.getJointPose(joint,space)
          if (pose) {
            const {x,y,z}=pose.transform.position
            joints.set([x,y,z,pose.radius||.008],index)
          }
          index+=4
        }
        if (index===joints.length) hands.push(joints)
      }
      if (source===run.grab) {
        grip=source.gripSpace ? frame.getPose(source.gripSpace,space)?.transform.matrix : ray
      }
    }
    if (!run.placed) {
      if (run.source) surface=frame.getHitTestResults(run.source)[0]?.getPose(space)?.transform.matrix
      if (run.surface!==!!surface) {
        run.surface=!!surface
        this.emit('placement',{placed:false,surface:run.surface})
      }
    }
    const error=this.canvas.trogonXR({op:'frame',time,views,head:pose.transform.matrix,
      target:layer.framebuffer,transparent:run.ar || session.environmentBlendMode!=='opaque',
      rays,hands,grip,surface,...run.anchors?.update(frame)})
    if (error) throw Error(error)
    // The native frame is still active for hand joints, gamepads and user callbacks.
    this.emit('frame',{frame,time,pose,space,layer})
  }

  finish(run) {
    if (this.current!==run) return
    for (const remove of run.listeners) remove()
    if (run.raf!=null) {
      try { run.session.cancelAnimationFrame(run.raf) } catch {}
    }
    try { run.source?.cancel() } catch {}
    run.state='ending'
    run.anchors?.replace()
    run.depth?.close()
    if (run.begun) this.canvas.trogonXR?.({op:'end'})
    this.current=null
    this.emit('statechange','idle')
  }

  async end() {
    const run=this.current
    if (!run) return
    if (run.stopping) return run.stopping
    run.state='ending'
    this.emit('statechange',run.state)
    if (!run.session) {
      this.finish(run)
      return
    }
    run.stopping=run.session.end()
    try { await run.stopping }
    finally { this.finish(run) }
  }
}
// One model placement per session. Device-owned persistent handles are
// kept separate from transient anchors, which we release when superseded.
class TrogonXRAnchors {
  constructor(viewer,run) {
    this.viewer=viewer
    this.run=run
    this.current=null
    this.restoring=null
    this.deleting=null
    this.lastState='none'
    this.lastHandle=null
  }

  get state() { return this.restoring ? 'restoring' : this.current?.state || 'none' }
  get handle() { return this.current?.handle || null }
  get handles() {
    try { return Array.from(this.run.session.persistentAnchors || []) }
    catch { return [] }
  }
  get canSave() {
    const a=this.current
    return this.state==='tracking' && !a.handle && !a.saving &&
      typeof a.anchor.requestPersistentHandle==='function' &&
      typeof this.run.session.restorePersistentAnchor==='function' &&
      typeof this.run.session.deletePersistentAnchor==='function'
  }
  notify(force=false) {
    if (this.viewer.current!==this.run || this.run.state!=='presenting') return
    const {state,handle}=this
    if (!force && state===this.lastState && handle===this.lastHandle) return
    this.lastState=state
    this.lastHandle=handle
    this.viewer.emit('anchorchange',{state,handle})
  }
  replace(next=null) {
    const old=this.current
    this.current=next
    this.restoring?.cancel()
    this.restoring=null
    if (old?.anchor && !old.handle && !old.saving) {
      try { old.anchor.delete() } catch {}
    }
    this.notify()
  }
  queue() {
    this.replace({state:'creating',queued:true})
  }
  async create(item,frame) {
    item.queued=false
    try {
      // Use the exact fitted orientation and pivot, even for a controller
      // release or when the preview was placed without a hit-test result.
      const p=this.viewer.canvas.trogonXR({op:'pose'})
      if (!p) throw Error('Placement is unavailable')
      const pose=new XRRigidTransform(p.position,p.orientation)
      const anchor=await frame.createAnchor(pose,this.run.space)
      if (this.current!==item) {
        anchor.delete()
        return
      }
      item.anchor=anchor
    } catch {
      if (this.current!==item) return
      // Keep the fixed placement on devices that cannot track this point.
      item.state='failed'
      this.notify()
    }
  }
  update(frame) {
    const item=this.current
    if (!item) return
    if (item.queued) this.create(item,frame)
    if (!item.anchor) return
    let anchor
    try {
      if (!frame.trackedAnchors || frame.trackedAnchors.has(item.anchor))
        anchor=frame.getPose(item.anchor.anchorSpace,this.run.space)?.transform.matrix
    } catch { /* Tracking can disappear between frames. */ }
    const anchorCut=item.state!=='tracking'
    item.state=anchor?'tracking':'lost'
    this.notify()
    if (this.current===item) return {anchor,anchorCut,untracked:!anchor}
  }
  async save() {
    const item=this.current
    if (item?.saving) return item.saving
    if (item?.handle) return item.handle
    if (!this.canSave) throw new DOMException('Place a tracked model before saving','InvalidStateError')
    const save=async()=>{
      const handle=await item.anchor.requestPersistentHandle()
      if (!handle) throw Error('Device did not save the anchor')
      item.handle=handle
      return handle
    }
    item.saving=save()
    try { return await item.saving }
    finally {
      item.saving=null
      if (!item.handle && this.current!==item) {
        try { item.anchor.delete() } catch {}
      }
      this.notify(true)
    }
  }
  async restore(handle) {
    if (!this.handles.includes(handle)) throw new DOMException('Saved place not found','NotFoundError')
    if (this.restoring || this.deleting || this.run.grab || this.current?.saving)
      throw new DOMException('Another placement operation is active','InvalidStateError')
    if (this.handle===handle && this.state==='tracking') return
    // A device may keep looking for a saved location indefinitely.
    // Moving the model or leaving AR cancels the application request.
    const request=this.restoring={}
    const cancel=new Promise((_,reject)=>{
      request.cancel=()=>reject(new DOMException('Placement cancelled','AbortError'))
    })
    try {
      const lookup=this.run.session.restorePersistentAnchor(handle)
      this.notify()
      const anchor=await Promise.race([lookup,cancel])
      if (request!==this.restoring || this.run.state!=='presenting')
        throw new DOMException('Placement cancelled','AbortError')
      this.restoring=null
      this.run.placed=true
      this.run.surface=false
      this.replace({anchor,handle,state:'restoring'})
      this.viewer.emit('placement',{placed:true,surface:false})
    } finally {
      if (request===this.restoring) {
        this.restoring=null
        this.notify()
      }
    }
  }
  async remove(handle) {
    if (!this.handles.includes(handle)) throw new DOMException('Saved place not found','NotFoundError')
    if (this.restoring || this.deleting) throw new DOMException('Another placement operation is active','InvalidStateError')
    this.deleting=handle
    try {
      await this.run.session.deletePersistentAnchor(handle)
      if (this.handle===handle && this.viewer.current===this.run) this.viewer.recenter()
    } finally {
      this.deleting=null
      this.notify(true)
    }
  }
}

// Draw one depth-only triangle into the active eye target, after the
// clear and before opaque or transparent objects. This also works with
// the offscreen target used by effects. XR textures belong to the frame.
class TrogonXRDepth {
  constructor(session,gl) {
    if (session.enabledFeatures && !session.enabledFeatures.includes('depth-sensing'))
      throw Error('Depth not granted')
    this.gl=gl
    this.format=session.depthDataFormat
    this.gpu=session.depthUsage==='gpu-optimized'
    if (!['unsigned-short','luminance-alpha','float32'].includes(this.format) ||
        (!this.gpu && session.depthUsage!=='cpu-optimized')) throw Error('Depth unavailable')
    if (this.gpu) this.binding=new XRWebGLBinding(session,gl)
    this.programs=new Map()
    this.maxSize=gl.getParameter(gl.MAX_TEXTURE_SIZE)
    this.sampler=gl.createSampler()
    for (const p of [gl.TEXTURE_MIN_FILTER,gl.TEXTURE_MAG_FILTER])
      gl.samplerParameteri(this.sampler,p,gl.NEAREST)
  }

  program(array) {
    if (this.programs.has(array)) return this.programs.get(array)
    const gl=this.gl
    const packed=this.gpu && this.format==='luminance-alpha'
    const integer=!packed && this.format!=='float32'
    const sampler=(integer?'u':'')+'sampler2D'+(array?'Array':'')
    const coord=array?'ivec3(pixel,layer)':'pixel'
    const decode=packed?'dot(value.ra,vec2(255.,65280.))':'float(value.r)'
    const vertex=`#version 300 es
      out vec2 uv;
      void main(){
        vec2 p=vec2((gl_VertexID<<1)&2,gl_VertexID&2);
        uv=vec2(p.x,1.-p.y);
        gl_Position=vec4(2.*p-1.,0.,1.);
      }`
    const fragment=`#version 300 es
      precision highp float;
      precision highp int;
      uniform highp ${sampler} sensor;
      uniform int layer;
      uniform mat4 mapping, projection;
      uniform float metres;
      uniform vec2 depthRange;
      in vec2 uv;
      out vec4 color;
      void main(){
        // Projected WebGL depth textures use framebuffer coordinates.
        vec2 viewUV=depthRange.x>0. ? vec2(uv.x,1.-uv.y) : uv;
        vec2 xy=(mapping*vec4(viewUV,0.,1.)).xy;
        if(any(lessThan(xy,vec2(0.)))||any(greaterThanEqual(xy,vec2(1.)))) discard;
        ivec2 pixel=ivec2(xy*vec2(textureSize(sensor,0).xy));
        ${integer?'uvec4':'vec4'} value=texelFetch(sensor,${coord},0);
        float raw=${decode};
        if(!(raw>0.)||isinf(raw)) discard;
        float z=raw*metres;
        if(depthRange.x>0.) {
          if(raw>=1.) discard;
          z=depthRange.x/mix(1.,depthRange.x/depthRange.y,raw);
        }
        // Depth is measured perpendicular to the camera plane in metres.
        // Allow 1 cm of surface noise where the model meets the floor.
        vec4 clip=projection*vec4(0.,0.,-z-.01,1.);
        if(!(clip.w>0.)) discard;
        gl_FragDepth=clamp(.5+.5*clip.z/clip.w,0.,1.);
        color=vec4(0.);
      }`
    const program=gl.createProgram()
    for (const [type,text] of [[gl.VERTEX_SHADER,vertex],[gl.FRAGMENT_SHADER,fragment]]) {
      const shader=gl.createShader(type)
      gl.shaderSource(shader,text)
      gl.compileShader(shader)
      gl.attachShader(program,shader)
      gl.deleteShader(shader)
    }
    gl.linkProgram(program)
    if (!gl.getProgramParameter(program,gl.LINK_STATUS)) {
      const message=gl.getProgramInfoLog(program)
      gl.deleteProgram(program)
      throw Error('Depth shader failed to link. '+message)
    }
    const result={program}
    for (const name of ['mapping','projection','metres','layer','depthRange'])
      result[name]=gl.getUniformLocation(program,name)
    this.programs.set(array,result)
    return result
  }

  draw(frame,eye) {
    const gl=this.gl
    if (this.failed || gl.isContextLost()) return -1
    let info,texture,data,layer,scale,mapping,array=false,near=0,far=0
    try {
      if (frame.session.depthActive===false) return -1
      info=this.gpu ? this.binding.getDepthInformation(eye) : frame.getDepthInformation(eye)
      if (!info || info.isValid===false) return -1
      const {width,height}=info
      // Some GPU runtimes expose a hardware depth attachment together
      // with its own clipping range instead of a linear metric image.
      if (this.gpu && this.format==='float32' && info.depthNear>0 && info.depthFar>info.depthNear) {
        near=info.depthNear
        far=info.depthFar
      }
      scale=near ? 1 : info.rawValueToMeters
      mapping=info.normDepthBufferFromNormView.matrix
      if (!(scale>0 && Number.isFinite(scale)) || !Number.isInteger(width) || !Number.isInteger(height) ||
          width<1 || height<1 || width>this.maxSize || height>this.maxSize ||
          mapping.length!==16 || !mapping.every(Number.isFinite)) return -1
      if (this.gpu) {
        texture=info.texture
        array=info.textureType==='texture-array'
        layer=info.imageIndex
        if (!texture || (array && (!Number.isInteger(layer) || layer<0))) return -1
      } else {
        data=this.format==='float32' ? new Float32Array(info.data) : new Uint16Array(info.data)
        if (data.length!==width*height) return -1
      }
    } catch { return -1 } // An unavailable frame must never reuse old depth.
    const target=array ? gl.TEXTURE_2D_ARRAY : gl.TEXTURE_2D
    try {
      const p=this.program(array)
      gl.activeTexture(gl.TEXTURE0)
      if (data) {
        const {width,height}=info
        const fp=this.format==='float32'
        const format=fp?gl.RED:gl.RED_INTEGER, type=fp?gl.FLOAT:gl.UNSIGNED_SHORT
        if (!this.texture) this.texture=gl.createTexture()
        gl.bindTexture(target,this.texture)
        gl.pixelStorei(gl.UNPACK_ALIGNMENT,1)
        if (this.width!==width || this.height!==height) {
          gl.texImage2D(target,0,fp?gl.R32F:gl.R16UI,width,height,0,format,type,data)
          this.width=width
          this.height=height
        } else gl.texSubImage2D(target,0,0,0,width,height,format,type,data)
      } else gl.bindTexture(target,texture)
      gl.bindSampler(0,this.sampler)
      gl.useProgram(p.program)
      gl.uniformMatrix4fv(p.mapping,false,mapping)
      gl.uniformMatrix4fv(p.projection,false,eye.projectionMatrix)
      gl.uniform1f(p.metres,scale)
      gl.uniform2f(p.depthRange,near,far)
      if (array) gl.uniform1i(p.layer,layer)
      gl.bindVertexArray(null)
      gl.disable(gl.CULL_FACE)
      gl.disable(gl.BLEND)
      gl.colorMask(false,false,false,false)
      gl.drawArrays(gl.TRIANGLES,0,3)
      return data?.byteLength||0
    } catch (e) {
      this.failed=true
      console.warn('AR depth occlusion disabled',e)
      return -1
    } finally {
      gl.colorMask(true,true,true,true)
      if (data) gl.pixelStorei(gl.UNPACK_ALIGNMENT,4)
      gl.bindSampler(0,null)
      gl.bindTexture(target,null)
    }
  }

  close() {
    const gl=this.gl
    if (this.texture) gl.deleteTexture(this.texture)
    gl.deleteSampler(this.sampler)
    for (const {program} of this.programs.values()) gl.deleteProgram(program)
  }
}

window.TrogonXR=TrogonXR
