// Create a self-contained, double-clickable viewer with a local model.
const {readFileSync,statSync,writeFileSync}=require('node:fs')
const {basename,join,extname}=require('node:path')
const {parseArgs}=require('node:util')

// This function is serialized into the page. Use the normal file selection
// path so embedded resources have the same resolution and lifetime rules.
function openEmbeddedModel(files,camera) {
  const el=id=>document.getElementById(id)
  const selection=new DataTransfer()
  for(const [name,encoded] of files){
    let bytes
    if(Uint8Array.fromBase64)bytes=Uint8Array.fromBase64(encoded)
    else {
      const raw=atob(encoded)
      bytes=new Uint8Array(raw.length)
      for(let i=0;i<raw.length;i++)bytes[i]=raw.charCodeAt(i)
    }
    selection.items.add(new File([bytes],name))
  }
  const file=el(/\.scene$/i.test(files[0][0])?'studyFile':'file')
  file.files=selection.files
  file.dispatchEvent(new Event('change'))
  if(!el('usdPanel').hidden){
    el('usdRoot').value=files[0][0]
    el('usdRoot').dispatchEvent(new Event('change'))
  }
  if(!camera || el('cancel').hidden)return
  const observer=new MutationObserver(()=>{
    if(!el('cancel').hidden)return
    observer.disconnect()
    if(el('imported').textContent===files[0][0] && camera<=window.trogon.cameras().length){
      window.trogon.camera(camera)
    }
  })
  observer.observe(el('cancel'),{attributes:true,attributeFilter:['hidden']})
}

function pack(dir,out,paths,camera,study){
  if(study!==undefined){
    if(paths.length||camera||!study||!/\.html$/i.test(out))throw Error('Use --study with a study name and no model paths')
    require('./gallery.js')
    if(!Object.values(trogonStudies).some(group=>Object.hasOwn(group,study)))throw Error('Unknown study '+study)
    const html=readFileSync(join(dir,'Trogon-Viewer.html'),'utf8')
    const marker='<script type="application/octet-stream" id="binary">'
    const index=html.indexOf(marker)
    if(index<0)throw Error('Missing embedded viewer')
    const data=JSON.stringify(study).replace(/</g,'\\u003c')
    const script='<script>window.addEventListener("trogon-ready",()=>{const el=document.getElementById("study");el.value='+data+';el.dispatchEvent(new Event("change"))},{once:true})</script>\n'
    writeFileSync(out,html.slice(0,index)+script+html.slice(index),{flag:'wx'})
    return
  }
  const model=/^\.(scene|glb|gltf|fbx|usdz|usd[ac]?|obj|ply|stl)$/i
  const layer=/^\.usd[ac]?$/i
  if(!paths.length || !model.test(extname(paths[0])) || !/\.html$/i.test(out) ||
    !Number.isSafeInteger(camera) || camera<0){
    throw Error('Usage: node standalone.cjs build-dir output.html model [resources...] [--camera=1]')
  }
  const files=new Map()
  let bytes=0
  for(const path of paths){
    const name=basename(path)
    if(files.has(name))throw Error('Duplicate filename '+name)
    if(files.size && model.test(extname(name)) && !(layer.test(extname(paths[0])) && layer.test(extname(name)))){
      throw Error('Supply one model and its resources')
    }
    const info=statSync(path)
    if(/\.scene$/i.test(paths[0])){
      if(paths.length!==1||camera||info.size>12*1024*1024)throw Error('Expected a single study of at most 12 MiB without --camera')
      const recipe=JSON.parse(readFileSync(path,'utf8'))
      if(!Array.isArray(recipe.meshes)||!recipe.meshes.length)throw Error('Missing scene meshes')
    }
    bytes+=info.size
    if(!info.isFile() || bytes>64*1024*1024)throw Error('Expected local files totaling at most 64 MiB')
    files.set(name,readFileSync(path).toString('base64'))
  }
  const html=readFileSync(join(dir,'Trogon-Viewer.html'),'utf8')
  if(!html.includes('id="binary"') || !html.includes("'trogon-ready'"))throw Error('Build the offline viewer first')
  // Escape names as script data, including markup and line separators.
  const data=JSON.stringify([...files]).replace(/</g,'\\u003c').replace(/\u2028/g,'\\u2028').replace(/\u2029/g,'\\u2029')
  const script='<script>\nwindow.addEventListener("trogon-ready",()=>('+openEmbeddedModel.toString()+')('+data+','+camera+'),{once:true})\n</script>\n'
  const marker='<script type="application/octet-stream" id="binary">'
  const index=html.indexOf(marker)
  if(index<0)throw Error('Missing embedded viewer')
  writeFileSync(out,html.slice(0,index)+script+html.slice(index),{flag:'wx'})
}
if(require.main===module){
  const {values,positionals:[dir,out,...files]}=parseArgs({allowPositionals:true,options:{camera:{type:'string',default:'0'},study:{type:'string'}}})
  pack(dir,out,files,Number(values.camera),values.study)
}
