// Compare Trogon intersections with the installed Three.js package.
// Run with the smoke suite, or pass a standalone viewer HTML file.
const assert = require('node:assert/strict')
const THREE = require('three')

async function checkRaycast(page) {
  const positions=[[-1.6,-1,0],[1.6,-1,0],[0,1.55,0]]
  const meshes=[
    {name:'Far',kind:'triangles',positions,position:[0,0,-1],rotation:[0,.22,0],pickLayers:4},
    {name:'Middle',kind:'triangles',positions,scale:[-1.2,.9,1],pickLayers:2},
    {name:'Near',kind:'triangles',positions,position:[0,0,1],rotation:[.15,0,0]},
    {name:'Marker',kind:'points',positions:[[.16,0,2.25]],pickLayers:0x80000000},
    {name:'Edge',kind:'lines',positions:[[-1,.2,2],[1,.2,2]],pickLayers:8}
  ]
  const objects=meshes.map(m=>{
    const geometry=new THREE.BufferGeometry()
    geometry.setAttribute('position',new THREE.Float32BufferAttribute(m.positions.flat(),3))
    const obj=m.kind==='points'?new THREE.Points(geometry):
      m.kind==='lines'?new THREE.LineSegments(geometry):new THREE.Mesh(geometry)
    obj.name=m.name
    obj.layers.mask=m.pickLayers??1
    if(m.position)obj.position.fromArray(m.position)
    if(m.scale)obj.scale.fromArray(m.scale)
    if(m.rotation)obj.rotation.set(...m.rotation)
    obj.updateMatrixWorld()
    return obj
  })
  const queries=[]
  for(let y=-4;y<=4;y++) for(let x=-6;x<=6;x++) {
    queries.push([[.13,-.04,5],[x*.28-.13,y*.31+.04,-5],{layers:7}])
  }
  const options={pointThreshold:.18,lineThreshold:.22}
  for(const extra of [{},{layers:0x80000000},{limit:2},{near:4.5,far:5.5},{layers:6},{layers:8,lineThreshold:.1}]) {
    queries.push([[0,0,5],[0,0,-2],{...options,...extra}])
  }
  const result=await page.evaluate(({meshes,queries})=>{
    const t=window.trogon
    t.render({meshes})
    const rejected=[]
    for(const settings of [{near:3,far:2},{limit:4097},{layers:-1},{pointThreshold:NaN}]){
      try{t.pickAll(0,0,settings)}catch(e){rejected.push(e.name)}
    }
    return {
      hits:queries.map(q=>t.raycast(...q)),
      nearest:t.pick(0,0),screen:t.pickAll(0,0),only:t.pick(0,0,{layers:2}),
      zero:t.raycast([0,0,0],[0,0,0]), rejected
    }
  },{meshes,queries})
  assert.deepEqual(result.rejected,Array(4).fill('RangeError'))
  assert.deepEqual(result.zero,[])
  assert.deepEqual(result.nearest,result.screen[0])
  assert.equal(result.only.name,'Middle')
  assert(result.screen.length>=2)
  assert(result.screen.every((h,i)=>!i||h.distance>=result.screen[i-1].distance))
  const summary={three:THREE.REVISION,rays:queries.length,hits:0,screen:result.screen.map(h=>h.name),maxError:0}
  const close=(a,b)=>{
    const delta=Math.abs(a-b)
    assert(delta<.00001,JSON.stringify({a,b,delta}))
    summary.maxError=Math.max(summary.maxError,delta)
  }
  for(const [i,[origin,direction,o]] of queries.entries()){
    const ray=new THREE.Raycaster(new THREE.Vector3(...origin),new THREE.Vector3(...direction).normalize(),o.near??0,o.far??Infinity)
    ray.layers.mask=o.layers??0xffffffff
    ray.params.Points.threshold=o.pointThreshold??0
    ray.params.Line.threshold=o.lineThreshold??0
    const refs=ray.intersectObjects(objects).slice(0,o.limit??Infinity)
    const hits=result.hits[i]
    assert.deepEqual(hits.map(h=>h.name),refs.map(h=>h.object.name),'ray '+i)
    summary.hits+=hits.length
    for(const [j,h] of hits.entries()){
      const ref=refs[j]
      close(h.distance,ref.distance)
      if(ref.object.isMesh){
        assert.equal(h.face,ref.faceIndex)
        assert.deepEqual(h.indices,[ref.face.a,ref.face.b,ref.face.c])
        h.barycentric.forEach((n,k)=>close(n,ref.barycoord.getComponent(k)))
      }
      // The viewer returns the point center, Three returns its projection.
      const pos=ref.object.isPoints?ref.object.geometry.attributes.position.array:ref.point.toArray()
      h.point.forEach((n,k)=>close(n,pos[k]))
      close(h.distanceToRay,ray.ray.distanceToPoint(new THREE.Vector3(...pos)))
    }
  }
  console.log('Ordered picking, layer masks and world thresholds passed',JSON.stringify(summary))
  return summary
}
module.exports=checkRaycast
if(require.main===module){
  const {chromium}=require('playwright')
  const {pathToFileURL}=require('node:url')
  ;(async()=>{
    const browser=await chromium.launch({args:['--enable-unsafe-swiftshader','--use-angle=swiftshader']})
    try{
      const page=await browser.newPage()
      page.on('pageerror',err=>console.error(err.message))
      await page.goto(pathToFileURL(process.argv[2]).href)
      await page.waitForFunction(()=>!!window.trogon)
      await checkRaycast(page)
    }finally{await browser.close()}
  })().catch(e=>{console.error(e);process.exitCode=1})
}
