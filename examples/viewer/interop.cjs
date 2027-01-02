// Run after smoke.cjs. Compare the original and re-exported Pip in Three.js,
// including transformed vertices, skinning and morphs at several clip times.
const {chromium} = require('playwright')
const {readFile} = require('node:fs/promises')
const {join,dirname} = require('node:path')
const assert = require('node:assert/strict')

async function run() {
  const exported = process.argv[2]
  if (!exported) throw new Error('Pass the path to chromium-webgl-robot.glb from smoke.cjs')
  const three = dirname(require.resolve('three'))
  const surfaces = process.argv[3] || exported.replace(/-robot\.glb$/, '-finishes.glb')
  const files = new Map([
    ['/original.glb',join(__dirname,'pip.glb')],
    ['/export.glb',exported],
    ['/export.gltf',exported.replace(/-robot\.glb$/, '-robot.gltf')],
    ['/surfaces.glb',surfaces],
    ['/cube.obj',exported.replace(/-robot\.glb$/, '-cube.obj')],
    ['/cube.stl',exported.replace(/-robot\.glb$/, '-cube.stl')],
    ['/three.module.js',join(three,'three.module.js')],
    ['/three.core.js',join(three,'three.core.js')]
  ])
  for (const name of ['loaders/GLTFLoader.js','loaders/FBXLoader.js','libs/fflate.module.js','curves/NURBSCurve.js','curves/NURBSUtils.js','loaders/OBJLoader.js','loaders/STLLoader.js','loaders/PLYLoader.js','utils/BufferGeometryUtils.js','utils/SkeletonUtils.js']) {
    files.set('/'+name, join(three,'../examples/jsm',name))
  }
  const layers = process.argv[4]
  if(layers) {
    files.set('/ferris.poses',join(__dirname,'../../graphics/scene3d/testdata/ferris.poses'))
    files.set('/ferris.json',join(__dirname,'../../graphics/scene3d/testdata/ferris.json'))
    files.set('/octopus.poses',join(__dirname,'../../graphics/scene3d/testdata/octopus.poses'))
    files.set('/pinwheels.poses',join(__dirname,'../../graphics/scene3d/testdata/pinwheels.poses'))
    files.set('/kettle.poses',join(__dirname,'../../graphics/scene3d/testdata/kettle.poses'))
    files.set('/lanterns.poses',join(__dirname,'../../graphics/scene3d/testdata/lanterns.poses'))
    files.set('/ray.poses',join(__dirname,'../../graphics/scene3d/testdata/ray.poses'))
    files.set('/flight.poses',join(__dirname,'../../graphics/scene3d/testdata/flight.poses'))
    files.set('/bloom.poses',join(__dirname,'../../graphics/scene3d/testdata/bloom.poses'))
    files.set('/koi.fbx',join(__dirname,'../../graphics/scene3d/testdata/koi.fbx'))
    files.set('/koi.json',join(__dirname,'../../graphics/scene3d/testdata/koi.json'))
    for (const name of ['ferris.glb','ferris-pose.glb','octopus.glb','octopus-pose.glb','pinwheels.glb','pinwheels-pose.glb','kettle.glb','kettle-pose.glb','lanterns.glb','lanterns-pose.glb','ray.glb','ray-pose.glb','flight.glb','flight-pose.glb','vessel.glb','bloom.glb','koi.glb','cube.ply','cloud.ply','aurora.glb','aurora.gltf','avif.gltf','avif.glb','wave.gltf','wave.glb','wave-pose.glb']) {
      files.set('/'+name,exported.replace(/-robot\.glb$/, '-'+name))
    }
    files.set('/layers.glb',layers)
    files.set('/layers.gltf',join(dirname(layers),'layers.gltf'))
    for(const ext of ['glb','gltf']) files.set('/strip.'+ext,exported.replace(/-robot\.glb$/, '-strip.'+ext))
    files.set('/variants.glb',exported.replace(/-robot\.glb$/, '-variants.glb'))
  }
  // Optional directory populated by the WebGL skin cases in morph.cjs.
  const rigDir=process.argv[5]
  if (rigDir) for (const mode of ['points','lines']) {
    for (const ext of ['.gltf','.glb','-pose.glb']) {
      const name='rig-'+mode+ext
      files.set('/'+name,join(rigDir,name))
    }
  }
  const browser = await chromium.launch()
  try {
    const page = await browser.newPage()
    await page.route('**/*', async route => {
      const path = new URL(route.request().url()).pathname
      if (path==='/') return route.fulfill({contentType:'text/html',body:
        '<script type="importmap">{"imports":{"three":"/three.module.js"}}</script>'})
      if (!files.has(path)) return route.abort()
      await route.fulfill({contentType:path.endsWith('.glb')?'model/gltf-binary':path.endsWith('.gltf')?'model/gltf+json':'text/javascript',
        body:await readFile(files.get(path))})
    })
    await page.goto('http://localhost/')
    const result = await page.evaluate(async ([withLayers,withRig]) => {
      const T = await import('three')
      const {GLTFLoader} = await import('/loaders/GLTFLoader.js')
      const loader = new GLTFLoader()
      const models = await Promise.all(['/original.glb','/export.glb','/export.gltf'].map(async path => {
        const {scene,animations} = await loader.loadAsync(path)
        const meshes = [], rig = []
        scene.traverse(obj => {
          if (obj.isSkinnedMesh) meshes.push(obj)
          if (obj.isCamera || obj.isLight) rig.push(obj)
        })
        return {scene,animations,meshes,rig,mixer:new T.AnimationMixer(scene)}
      }))
      // GLTFLoader makes Points and Line objects for these modes. Evaluate
      // their loaded influences with Three's SkinnedMesh transformation
      // explicitly, since those object classes do not bind a skeleton.
      async function checkRig(mode) {
        const base='/rig-'+mode
        const read=async path=>{
          const model=await loader.loadAsync(path)
          model.scene.traverse(o=>{
            if (mode==='points' ? o.isPoints : o.isLine) model.part=o
          })
          if (!model.part) throw Error('Missing '+mode+' in '+path)
          return model
        }
        const snapshot=await read(base+'-pose.glb')
        const saved=snapshot.part.geometry.attributes.position
        const p=new T.Vector3(),q=new T.Vector3(),d=new T.Vector3()
        let vertices=0,maxError=0
        for (const suffix of ['.gltf','.glb']) {
          const {scene,parser,part,animations}=await read(base+suffix)
          const skeleton=await parser.getDependency('skin',0)
          const mixer=new T.AnimationMixer(scene)
          mixer.clipAction(animations[0]).play()
          mixer.setTime(1)
          scene.updateMatrixWorld(true)
          const geometry=part.geometry
          const skin=new T.SkinnedMesh(geometry,part.material)
          skin.bind(skeleton,new T.Matrix4())
          const morph=part.morphTargetInfluences
          if (morph[0]!==1 || morph[1]!==-.5 || geometry.attributes.position.count!==saved.count)
            throw Error('Rig animation changed for '+base+suffix)
          const target=geometry.morphAttributes.position[0]
          for (let i=0;i<saved.count;i++) {
            p.fromBufferAttribute(geometry.attributes.position,i)
            p.addScaledVector(d.fromBufferAttribute(target,i),morph[0])
            skin.applyBoneTransform(i,p)
            q.fromBufferAttribute(saved,i).applyMatrix4(snapshot.part.matrixWorld)
            maxError=Math.max(maxError,p.distanceTo(q))
            vertices++
          }
        }
        return {vertices,maxError}
      }
      const summary = m => ({parts:m.meshes.length,clips:m.animations.map(a=>a.name),rig:m.rig.map(n=>n.type)})
      const properties = n => [...n.matrixWorld.elements,...(n.isCamera ? n.projectionMatrix.elements :
        [...n.color.toArray(),n.intensity,n.distance??0,n.angle??0,n.penumbra??0])]
      let vertices=0, maxError=0, maxRigError=0
      const [source,output,json] = models
      const a=new T.Vector3(), b=new T.Vector3()
      for (const clip of source.animations) {
        for (const m of models) {
          m.mixer.stopAllAction()
          m.mixer.clipAction(m.animations.find(c=>c.name===clip.name)).play()
        }
        for (const time of [0,.25,.6,.89,1.1]) {
          for (const m of models) {
            m.mixer.setTime(time)
            m.scene.updateMatrixWorld(true)
          }
          for (const other of [output,json]) {
            for (let i=0;i<source.rig.length;i++) {
              const left=properties(source.rig[i]), right=properties(other.rig[i])
              for (let j=0;j<left.length;j++) maxRigError=Math.max(maxRigError,Math.abs(left[j]-right[j]))
            }
            for (let i=0;i<source.meshes.length;i++) {
              const left=source.meshes[i], right=other.meshes[i]
              if (left.geometry.attributes.position.count!==right.geometry.attributes.position.count)
                throw new Error('Vertex count changed')
              for (let k=0;k<left.geometry.attributes.position.count;k++) {
                left.getVertexPosition(k,a).applyMatrix4(left.matrixWorld)
                right.getVertexPosition(k,b).applyMatrix4(right.matrixWorld)
                maxError=Math.max(maxError,a.distanceTo(b))
                if(other===output) vertices++
              }
            }
          }
        }
      }
      const surfaceModel=await loader.loadAsync('/surfaces.glb')
      const textures=new Set()
      let sampler=false
      surfaceModel.scene.traverse(o=>{
        if(!o.isMesh) return
        for (const [key,map] of Object.entries(o.material)){
          if(!map?.isTexture) continue
          if(!map.image.width || !map.image.height) throw new Error('Image missing for '+key)
          textures.add(key)
          if(key==='aoMap' && map.magFilter===T.NearestFilter && map.wrapT===T.ClampToEdgeWrapping) sampler=true
        }
      })
      const extensions={}
      if(withLayers) {
        // Independently check skinned positions against Blender's evaluated
        // mesh. Lock vertex indices at rest to detect the wrong animation.
        const {FBXLoader}=await import('/loaders/FBXLoader.js')
        const original=await new FBXLoader().loadAsync('/koi.fbx')
        const saved=await loader.loadAsync('/koi.glb')
        const reference=await (await fetch('/koi.json')).json()
        const fish=(scene,animations)=>{
          const meshes=[]
          let triangles=0
          scene.traverse(o=>{
            if(o.isMesh) triangles+=(o.geometry.index||o.geometry.attributes.position).count/3
            if(o.isSkinnedMesh) meshes.push(o)
          })
          const mixer=new T.AnimationMixer(scene)
          const swim=animations.find(c=>c.name==='Swim')
          if(!swim) throw Error('Missing Swim animation')
          // Blender starts this FBX take at frame one. The GLB uses
          // clip-relative time. Compare elapsed time from the first key.
          const first=Math.min(...swim.tracks.map(t=>t.times[0]))
          const action=mixer.clipAction(swim).setLoop(T.LoopOnce)
          action.clampWhenFinished=true
          action.play()
          const at=(m,i)=>m.getVertexPosition(i,new T.Vector3()).applyMatrix4(m.matrixWorld)
          const bindings=[]
          let maxError=0, samples=0
          for(const {time,points} of reference){
            mixer.setTime(time+first)
            scene.updateMatrixWorld(true)
            points.forEach((p,index)=>{
              const want=new T.Vector3(...p)
              if(time===0){
                let best=Infinity
                for(const m of meshes){
                  for(let i=0;i<m.geometry.attributes.position.count;i++){
                    const distance=at(m,i).distanceTo(want)
                    if(distance<best){best=distance;bindings[index]=[m,i]}
                  }
                }
              }
              maxError=Math.max(maxError,at(...bindings[index]).distanceTo(want))
              samples++
            })
          }
          return {triangles,samples,maxError, duration:swim.duration, first}
        }
        extensions.koiFBX=fish(original,original.animations)
        extensions.koiGLB=fish(saved.scene,saved.animations)
        const readMaterial=async file=>{
          const model=await loader.loadAsync(file)
          let material
          model.scene.traverse(o=>{if(o.isMesh) material=o.material})
          return material
        }
        const left=await readMaterial('/layers.gltf')
        const right=await readMaterial('/layers.glb')
        extensions.dispersion=right.dispersion
        const matrices=new Set()
        let maxError=0
        for (const [key,map] of Object.entries(left)) {
          if (!map?.isTexture) continue
          const out=right[key]
          if(!out?.isTexture || map.channel!==out.channel || map.wrapS!==out.wrapS || map.wrapT!==out.wrapT ||
            map.magFilter!==out.magFilter || map.minFilter!==out.minFilter) throw Error('Wrong sampler for '+key)
          map.updateMatrix()
          out.updateMatrix()
          matrices.add(JSON.stringify(out.matrix.elements))
          map.matrix.elements.forEach((v,i)=>{maxError=Math.max(maxError,Math.abs(v-out.matrix.elements[i]))})
        }
        extensions.transforms=matrices.size
        extensions.maxTransformError=maxError
        const readStrip=async path=>{
          const {scene}=await loader.loadAsync(path)
          let geometry
          scene.traverse(o=>{if(o.isMesh) geometry=o.geometry})
          const data={}
          for (const key of ['position','normal','tangent','uv']) {
            const attr=geometry.getAttribute(key)
            data[key]=Array.from({length:attr.count},(_,i)=>
              Array.from({length:attr.itemSize},(_,j)=>attr.getComponent(i,j)))
          }
          const indices=Array.from(geometry.index.array)
          data.faces=[]
          for(let i=0;i<indices.length;i+=3) {
            const face=indices.slice(i,i+3)
            const first=face.indexOf(Math.min(...face))
            data.faces.push(face.slice(first).concat(face.slice(0,first)))
          }
          return data
        }
        const strip=await readStrip('/strip.gltf')
        const triangles=await readStrip('/strip.glb')
        if(JSON.stringify(strip)!==JSON.stringify(triangles)) throw new Error('Quantized attributes or winding changed')
        extensions.stripTriangles=triangles.faces.length
        extensions.tangent=triangles.tangent[0]
        const wave=async path=>{
          const {scene,animations,parser}=await loader.loadAsync(path)
          let mesh
          scene.traverse(o=>{if(o.isMesh)mesh=o})
          const frame=mesh.geometry.attributes, values=[]
          let influence=0,uv0,uv1,color
          if(animations.length){
            const mixer=new T.AnimationMixer(scene)
            mixer.clipAction(animations[0]).play()
            mixer.setTime(1)
            influence=mesh.morphTargetInfluences[0]
            if(influence!==1)throw Error('Expected full wave influence')
            color=mesh.geometry.morphAttributes.color[0]
            // Evaluate the UV accessors with the weight from AnimationMixer.
            const target=parser.json.meshes[0].primitives[0].targets[0]
            uv0=await parser.getDependency('accessor',target.TEXCOORD_0)
            uv1=await parser.getDependency('accessor',target.TEXCOORD_1)
          }
          for(let i=0;i<frame.position.count;i++){
            for(const [base,delta] of [[frame.uv,uv0],[frame.uv1,uv1],[frame.color,color]]){
              for(let j=0;j<base.itemSize;j++)
                values.push(base.getComponent(i,j)+(delta && j<delta.itemSize?delta.getComponent(i,j)*influence:0))
            }
          }
          return values
        }
        const vase=await loader.loadAsync('/vessel.glb')
        const finish=extensions.vessel={triangles:0}
        vase.scene.traverse(mesh=>{
          if (!mesh.isMesh) return
          finish.triangles+=mesh.geometry.index.count/3
          const m=mesh.material
          if (m.normalMap) {
            finish.baseScale=m.map.repeat.toArray()
            finish.offset=m.map.offset.toArray()
            finish.normalScale=m.normalMap.repeat.toArray()
            finish.strength=m.normalScale.x
            finish.ior=m.ior
            finish.tangents=mesh.geometry.attributes.tangent?.count
            // Transformed textures can have separate wrappers. Check the
            // shared source and the actual roughness and metal samples.
            finish.packed=m.roughnessMap.image===m.metalnessMap.image
            const buffer=document.createElement('canvas')
            const ctx=buffer.getContext('2d')
            ctx.drawImage(m.roughnessMap.image,0,0)
            finish.texels=[2,16].map(i=>Array.from(ctx.getImageData(i,i,1,1).data))
          }
        })
        // Check both animated and static downloads against independently
        // evaluated OpenUSD positions in world space.
        const comparePoses=async(name,poseTime)=>{
          const model=await loader.loadAsync('/'+name+'.glb')
          const snapshot=await loader.loadAsync('/'+name+'-pose.glb')
          const samples=new DataView(await (await fetch('/'+name+'.poses')).arrayBuffer())
          const animator=new T.AnimationMixer(model.scene)
          const fly=animator.clipAction(model.animations[0])
          fly.setLoop(T.LoopOnce,1)
          fly.clampWhenFinished=true
          fly.play()
          const meshes=scene=>{
            const list=[]
            scene.updateMatrixWorld(true)
            scene.traverse(n=>{if(n.isMesh)list.push(n)})
            return list
          }
          const moving=meshes(model.scene), frozen=meshes(snapshot.scene)
          const layout={ferris:Array(18).fill('rigid'),octopus:[18,'rigid','rigid'],pinwheels:Array(9).fill('rigid'),lanterns:[96,0],flight:[0,0,0],kettle:[12,12,12],ray:[32,32,32]}[name]
          if(moving.length!==layout.length || frozen.length!==layout.length ||
             !moving.every((m,i)=>layout[i]==='rigid'? !m.isSkinnedMesh && !m.morphTargetInfluences : layout[i]?m.morphTargetInfluences?.length===layout[i]:m.isSkinnedMesh)) throw Error(name+' mesh mismatch')
          const metrics=extensions[name]={vertices:0,poseVertices:0,maxError:0,poseError:0}
          if(name==='ferris'){
            const {all}=await (await fetch('/ferris.json')).json()
            all.forEach(({path,color},i)=>{
              for(const mesh of [moving[i],frozen[i]]){
                const actual=mesh.material.color.toArray()
                if(!color.every((x,c)=>Math.abs(actual[c]-x)<1e-5))throw Error('Material mismatch on '+path)
              }
            })
            metrics.bindings=all.length
          }
          const expected=new T.Vector3(), actual=new T.Vector3()
          const distance=(mesh,i)=>mesh.getVertexPosition(i,actual).applyMatrix4(mesh.matrixWorld).distanceTo(expected)
          let offset=0
          const number=()=>{offset+=4;return samples.getFloat32(offset-4,true)}
          const count=()=>{offset+=4;return samples.getUint32(offset-4,true)}
          while(offset<samples.byteLength){
            const seconds=number()
            if(count()!==moving.length)throw Error(name+' sample mesh count')
            animator.setTime(seconds)
            model.scene.updateMatrixWorld(true)
            moving.forEach((mesh,j)=>{
              const n=count()
              if(n!==mesh.geometry.attributes.position.count || n!==frozen[j].geometry.attributes.position.count)throw Error(name+' point count')
              for(let i=0;i<n;i++){
                expected.set(number(),number(),number())
                metrics.maxError=Math.max(metrics.maxError,distance(mesh,i))
                metrics.vertices++
                if(seconds===poseTime){
                  metrics.poseError=Math.max(metrics.poseError,distance(frozen[j],i))
                  metrics.poseVertices++
                }
              }
            })
          }
        }
        await comparePoses('flight',1.25)
        await comparePoses('ray',1.625)
        await comparePoses('lanterns',1)
        await comparePoses('kettle',1)
        await comparePoses('pinwheels',1)
        await comparePoses('ferris',1)
        await comparePoses('octopus',1)
        // Compare world matrices against the independent OpenUSD samples.
        const bloom=await loader.loadAsync('/bloom.glb')
        const samples=new DataView(await (await fetch('/bloom.poses')).arrayBuffer())
        let restCount=0
        bloom.scene.updateMatrixWorld(true)
        bloom.scene.traverse(n=>{if (n.isMesh && n.matrixWorld.determinant()!==0) restCount++})
        const clock=new T.AnimationMixer(bloom.scene)
        const action=clock.clipAction(bloom.animations[0])
        action.setLoop(T.LoopOnce,1)
        action.clampWhenFinished=true
        action.play()
        let offset=0
        const read=()=>{offset+=4;return samples.getFloat32(offset-4,true)}
        const index=()=>{offset+=4;return samples.getUint32(offset-4,true)}
        const stats=extensions.bloom={restCount,visible:[],matrices:0,maxError:0}
        while (offset<samples.byteLength) {
          const seconds=read(), count=index()
          clock.setTime(seconds)
          bloom.scene.updateMatrixWorld(true)
          let visible=0
          bloom.scene.traverse(n=>{
            if (!n.isMesh || n.matrixWorld.determinant()===0) return
            if (++visible>count) throw Error('Unexpected visible instance at '+seconds)
            const row=index(), prototype=index()
            if (!n.name.startsWith(prototype?'Bud':'Petal')) throw Error('Incorrect prototype at row '+row)
            for (const component of n.matrixWorld.elements) stats.maxError=Math.max(stats.maxError, Math.abs(read()-component))
            stats.matrices++
          })
          if (visible!==count) throw Error('Expected '+count+' visible at '+seconds+', got '+visible)
          stats.visible.push(visible)
        }
        const wavePose=await wave('/wave-pose.glb')
        const errors=[]
        for(const path of ['/wave.gltf','/wave.glb']){
          const values=await wave(path)
          if(values.length!==wavePose.length)throw Error('Wave attribute count changed')
          values.forEach((x,i)=>errors.push(Math.abs(x-wavePose[i])))
        }
        extensions.waveComponents=errors.length
        extensions.waveError=Math.max(...errors)
        const readTile=async path=>{
          const {scene}=await loader.loadAsync(path)
          let tile
          scene.traverse(o=>{if(o.material?.map) tile=o.material.map.image})
          const canvas=document.createElement('canvas')
          canvas.width=tile.width
          canvas.height=tile.height
          const ctx=canvas.getContext('2d')
          ctx.drawImage(tile,0,0)
          return {width:tile.width,height:tile.height,rgba:Array.from(ctx.getImageData(3,3,1,1).data)}
        }
        extensions.avif=await readTile('/avif.gltf')
        extensions.png=await readTile('/avif.glb')
        const {PLYLoader}=await import('/loaders/PLYLoader.js')
        const ply=new PLYLoader()
        const cloud=await ply.loadAsync('/cloud.ply')
        extensions.cloudPoints=cloud.attributes.position.count
        extensions.cloudColor=cloud.attributes.color.getY(1)
        const cube=await ply.loadAsync('/cube.ply')
        extensions.plyFaces=cube.index.count/3
        for (const ext of ['glb','gltf']) {
          const {scene}=await loader.loadAsync('/aurora.'+ext)
          const count={segments:0,points:0,loops:0,strips:0}
          scene.traverse(o=>{
            if(!o.geometry) return
            const n=o.geometry.index.count
            if(!o.geometry.attributes.color) throw new Error('Lost vertex colors on '+o.name)
            if(o.isPoints) count.points+=n
            else if(o.isLineLoop) {count.loops++;count.segments+=n}
            else if(o.isLineSegments) count.segments+=n/2
            else if(o.isLine) {count.strips++;count.segments+=n-1}
            else throw new Error('Unexpected primitive '+o.type)
          })
          extensions[ext+'Aurora']=count
        }
        const {parser}=await loader.loadAsync('/variants.glb')
        extensions.variants=parser.json.extensions.KHR_materials_variants.variants.map(v=>v.name)
      }
      const {OBJLoader}=await import('/loaders/OBJLoader.js')
      const {STLLoader}=await import('/loaders/STLLoader.js')
      const obj=await new OBJLoader().loadAsync('/cube.obj')
      const stl=await new STLLoader().loadAsync('/cube.stl')
      const positions=obj.children[0].geometry.attributes.position
      if (positions.count!==stl.attributes.position.count) throw new Error('OBJ and STL vertex counts differ')
      let geometryError=0
      for (let i=0;i<positions.count;i++) {
        a.fromBufferAttribute(positions,i)
        b.fromBufferAttribute(stl.attributes.position,i)
        geometryError=Math.max(geometryError,a.distanceTo(b))
      }
      if (withRig) {
        extensions.rigPoints=await checkRig('points')
        extensions.rigLines=await checkRig('lines')
      }
      return {three:T.REVISION,...extensions,cubeTriangles:positions.count/3,geometryError,source:summary(source),output:summary(output),json:summary(json),verticesPerExport:vertices,maxError,maxRigError,
        textures:Array.from(textures).sort(),sampler}
    },[Boolean(layers),Boolean(rigDir)])
    console.log(JSON.stringify(result,null,2))
    if(rigDir) for (const r of [result.rigPoints,result.rigLines]) {
      assert.equal(r.vertices,32768)
      assert(Number.isFinite(r.maxError) && r.maxError<2e-6)
    }
    if(layers) {
      for(const koi of [result.koiFBX,result.koiGLB]){
        assert.equal(koi.triangles,2144)
        assert.equal(koi.samples,42)
        assert(Math.abs(koi.duration-koi.first-2)<1e-5)
        assert(Number.isFinite(koi.maxError) && koi.maxError<1e-4)
      }
      assert.equal(result.vessel.triangles,4464)
      assert.deepEqual(result.vessel.baseScale,[16,16])
      assert.deepEqual(result.vessel.normalScale,[-16,16])
      assert.deepEqual(result.vessel.offset,[.25,-14.875])
      assert.equal(result.vessel.tangents,657)
      assert(result.vessel.packed)
      assert.deepEqual(result.vessel.texels,[[255,99,32,255],[255,51,10,255]])
      assert(Math.abs(result.vessel.strength-1.3)<.00001 && Math.abs(result.vessel.ior-1.48)<.00001)
      assert.equal(result.ferris.bindings,18)
      assert.equal(result.ferris.vertices,256800)
      assert.equal(result.ferris.poseVertices,21400)
      assert(result.ferris.maxError<1e-5 && result.ferris.poseError<1e-5)
      assert.equal(result.octopus.vertices,234720)
      assert.equal(result.octopus.poseVertices,14670)
      assert(result.octopus.maxError<1e-5 && result.octopus.poseError<1e-5)
      assert.equal(result.pinwheels.vertices,138024)
      assert.equal(result.pinwheels.poseVertices,11502)
      assert(result.pinwheels.maxError<1e-5 && result.pinwheels.poseError<1e-5)
      assert.equal(result.kettle.vertices,280608)
      assert.equal(result.kettle.poseVertices,23384)
      assert(Number.isFinite(result.kettle.maxError) && result.kettle.maxError<1e-5)
      assert(Number.isFinite(result.kettle.poseError) && result.kettle.poseError<1e-6)
      assert.equal(result.lanterns.vertices,115200)
      assert.equal(result.lanterns.poseVertices,9600)
      assert(Number.isFinite(result.lanterns.maxError) && result.lanterns.maxError<1e-4)
      assert(Number.isFinite(result.lanterns.poseError) && result.lanterns.poseError<1e-4)
      assert.equal(result.ray.vertices,41484)
      assert.equal(result.ray.poseVertices,3457)
      assert(Number.isFinite(result.ray.maxError) && result.ray.maxError<1e-5)
      assert(Number.isFinite(result.ray.poseError) && result.ray.poseError<1e-5)
      assert.equal(result.flight.vertices,38520)
      assert.equal(result.flight.poseVertices,3852)
      assert(Number.isFinite(result.flight.maxError) && result.flight.maxError<1e-4)
      assert(Number.isFinite(result.flight.poseError) && result.flight.poseError<1e-4)
      assert.equal(result.bloom.restCount,188)
      assert.equal(result.bloom.matrices,1317)
      assert(Number.isFinite(result.bloom.maxError) && result.bloom.maxError<1e-4)
      assert.equal(result.waveComponents,64)
      assert(result.waveError!==null && result.waveError<1e-5)
      for(const t of [result.avif,result.png]){
        assert.equal(t.width,12)
        assert.equal(t.height,8)
        assert(t.rgba[1]>175 && t.rgba[0]<50 && t.rgba[3]===255)
      }
      assert(result.avif.rgba.every((v,i)=>Math.abs(v-result.png.rgba[i])<5))
      assert.equal(result.cloudPoints,3)
      assert.equal(result.cloudColor,1)
      assert.equal(result.plyFaces,12)
      assert.deepEqual(result.glbAurora,{segments:13883,points:1408,loops:3,strips:1})
      assert.deepEqual(result.gltfAurora,result.glbAurora)
      assert.equal(result.stripTriangles,2)
      assert.deepEqual(result.tangent,[0,1,0,-1])
      assert.equal(result.transforms,17)
      assert(result.maxTransformError<1e-5)
      assert.equal(result.dispersion,.625)
      assert.deepEqual(result.variants,['Lagoon','Midnight'])
    }
    assert.deepEqual(result.source,result.output)
    assert.deepEqual(result.source,result.json)
    assert.equal(result.cubeTriangles,12)
    assert.equal(result.geometryError,0)
    assert(result.sampler)
    assert.deepEqual(result.textures,['anisotropyMap','aoMap','clearcoatMap','clearcoatNormalMap','clearcoatRoughnessMap',
      'iridescenceMap','iridescenceThicknessMap','sheenColorMap','sheenRoughnessMap','specularColorMap','specularIntensityMap',
      'thicknessMap','transmissionMap'].sort())
    assert.equal(result.output.parts,24)
    assert.deepEqual(result.output.rig,['PerspectiveCamera','OrthographicCamera','PointLight','SpotLight','DirectionalLight'])
    assert(Number.isFinite(result.maxRigError) && result.maxRigError<1e-5)
    assert.deepEqual(result.output.clips,['Walk','Wave'])
    assert(result.verticesPerExport>0 && Number.isFinite(result.maxError) && result.maxError<1e-5)
  } finally { await browser.close() }
}
run().catch(err=>{console.error(err);process.exitCode=1})
