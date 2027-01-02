// Rebuild packed.glb from the baker's compressed test vectors with Node.
const {readFileSync,writeFileSync}=require("node:fs")
const {join}=require("node:path")
const data=name=>readFileSync(join(__dirname,"../../../content/assets/bake/testdata",name))
const bytes=[]
let offset=0
function add(buffer){
  const view={buffer:0,byteOffset:offset,byteLength:buffer.length}
  bytes.push(buffer,Buffer.alloc((-buffer.length)&3))
  offset+=(buffer.length+3)&~3
  return view
}
const draco="KHR_draco_mesh_compression",meshopt="EXT_meshopt_compression",basis="KHR_texture_basisu"
const triangle=add(data("triangle.drc"))
const vertices=add(data("triangle.meshopt"))
const image=add(data("tile.ktx2"))
const uv=add(Buffer.from(new Float32Array([0,0,1,0,0,1]).buffer))
const position={componentType:5126,count:3,type:"VEC3",min:[0,0,0],max:[1,1,0]}
const doc={
  asset:{version:"2.0"},extensionsRequired:[draco,meshopt,basis],extensionsUsed:[draco,meshopt,basis],
  scene:0,scenes:[{nodes:[0,1]}],nodes:[{mesh:0},{mesh:1,translation:[1.1,0,0]}],
  buffers:[{byteLength:offset},{byteLength:36,extensions:{[meshopt]:{fallback:true}}}],
  bufferViews:[triangle,{buffer:1,byteLength:36,byteStride:12,extensions:{[meshopt]:{...vertices,byteStride:12,count:3,mode:"ATTRIBUTES"}}},image,uv],
  accessors:[position,{componentType:5123,count:3,type:"SCALAR"},{...position,bufferView:1},{componentType:5126,count:3,type:"VEC2",bufferView:3}],
  meshes:[{primitives:[{attributes:{POSITION:0},indices:1,extensions:{[draco]:{bufferView:0,attributes:{POSITION:0}}}}]},
    {primitives:[{attributes:{POSITION:2,TEXCOORD_0:3},material:0}]}],
  images:[{bufferView:2,mimeType:"image/ktx2"}],textures:[{extensions:{[basis]:{source:0}}}],
  materials:[{pbrMetallicRoughness:{baseColorTexture:{index:0}}}]
}
const raw=JSON.stringify(doc)
const header=Buffer.from(raw+" ".repeat((-raw.length)&3))
const words=(...items)=>Buffer.from(new Uint32Array(items).buffer)
writeFileSync(join(__dirname,"packed.glb"),Buffer.concat([words(0x46546c67,2,28+offset+header.length,header.length,0x4e4f534a),header,words(offset,0x004e4942),...bytes]))
