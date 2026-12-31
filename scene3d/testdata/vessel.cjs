// Recreate vessel.obj from its lathe profile using Node.js.
const {writeFileSync}=require('node:fs')
const {join}=require('node:path')
const rings=[
  [.002,0,'Foot'],[.53,0],[.57,.025],[.57,.09],[.50,.11,'Gold'],[.50,.15,'Porcelain'],
  [.62,.23],[.76,.40],[.94,.73],[1,1.02],[.99,1.19],[.95,1.36],[.88,1.50],[.81,1.60,'Gold'],
  [.787,1.63,'Throat'],[.68,1.75],[.50,1.88],[.36,2.0],[.30,2.11],[.28,2.25],
  [.29,2.47],[.34,2.62],[.39,2.66,'Gold'],[.39,2.71],[.34,2.73,'Lining'],
  [.32,2.67],[.25,2.51],[.22,2.25],[.245,2.11],[.31,1.97],[.70,1.60],[.002,1.45]
]
const sides=72
const data=['mtllib vessel.mtl','s 1']
for(const [r,y] of rings){
  for(let i=0;i<=sides;i++){
    const u=i/sides,a=u*Math.PI*2
    data.push('v '+[r*Math.cos(a),y,r*Math.sin(a)].map(x=>x.toFixed(6)).join(' '))
    // Rotate the weave relative to the meridians.
    data.push('vt '+(u+y*.192).toFixed(6)+' '+(u-y*.192).toFixed(6))
  }
}
for(let k=0;k<rings.length-1;k++){
  const label=rings[k][2]
  if(label) data.push('usemtl '+label)
  for(let i=0;i<sides;i++){
    const a=k*(sides+1)+i+1,b=a+sides+1
    data.push('f '+[a,b,b+1,a+1].map(n=>n+'/'+n).join(' '))
  }
}
writeFileSync(join(__dirname,'vessel.obj'),data.join('\n')+'\n')
