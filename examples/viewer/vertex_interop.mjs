// Run on the tidal-motion.glb produced by the "vertices" smoke test.
import { readFile } from 'node:fs/promises'
import assert from 'node:assert/strict'
import { AnimationMixer, LoopOnce, REVISION, Vector3 } from 'three'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'

const file=await readFile(process.argv[2])
const {scene,animations}=await new GLTFLoader().parseAsync(
  file.buffer.slice(file.byteOffset,file.byteOffset+file.byteLength),'')
const mesh=scene.getObjectByName('Ripples')
assert.equal(animations.length,1)
assert.equal(animations[0].duration,4)
assert.equal(mesh.morphTargetInfluences.length,96)
const mixer=new AnimationMixer(scene)
const action=mixer.clipAction(animations[0])
action.clampWhenFinished=true
action.setLoop(LoopOnce,1).play()

// The smoke test edits the spatial frequency to 7, pauses at 0.45 s,
// and downloads the next four seconds at 24 intervals per second.
const point=new Vector3()
let worst=0
const count=mesh.geometry.attributes.position.count
assert.equal(count,65*41)
for(let frame=0;frame<=96;frame++){
  mixer.setTime(frame/24)
  for(let i=0;i<count;i++){
    mesh.getVertexPosition(i,point)
    const x=(i%65)/64-.5, y=Math.floor(i/65)/40-.5
    let z=0
    for(let k=0;k<4;k++){
      const a=.73+k*1.92
      const phase=7*(1+k*.33)*(x*Math.cos(a)+y*Math.sin(a))+(.45+frame/24)*1.5707963*(k+1)
      z+=.044/(1+k*.56)*Math.sin(phase)
    }
    worst=Math.max(worst,Math.abs(point.x-x),Math.abs(point.y-y),Math.abs(point.z-z))
  }
}
assert(worst<1e-5,'Largest vertex error '+worst)
console.log('Three.js r'+REVISION, count, 'vertices across 97 frames, maximum component error',worst)
