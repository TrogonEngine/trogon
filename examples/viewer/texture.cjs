const assert=require('node:assert/strict')
const {writeFile}=require('node:fs/promises')
const {join}=require('node:path')

// Compare an actual framebuffer pixel, including the effects of the sampler.
// Wait for the new pipeline on devices that compile asynchronously.
async function waitForPixel(page,timeout,match){
  const until=Date.now()+timeout
  let rgb
  do {
    await page.waitForTimeout(220)
    const shot=await page.screenshot({clip:{x:405,y:370,width:8,height:8},timeout})
    rgb=await page.evaluate(async src=>{
      const image=new Image()
      image.src='data:image/png;base64,'+src
      await image.decode()
      const ctx=document.createElement('canvas').getContext('2d')
      ctx.drawImage(image,0,0)
      return Array.from(ctx.getImageData(4,4,1,1).data.slice(0,3))
    },shot.toString('base64'))
    if(match(...rgb))return rgb
  }while(Date.now()<until)
  throw Error('Last texture pixel was '+rgb)
}

async function frameError(page,before,after){
  // Compare pixels independently of the PNG encoder.
  return page.evaluate(async images=>{
    const [a,b]=await Promise.all(images.map(async src=>{
      const img=new Image()
      img.src='data:image/png;base64,'+src
      await img.decode()
      const c=document.createElement('canvas')
      c.width=img.width;c.height=img.height
      const ctx=c.getContext('2d')
      ctx.drawImage(img,0,0)
      return ctx.getImageData(0,0,c.width,c.height).data
    }))
    let sum=0
    for(let i=0;i<a.length;i++)sum+=(a[i]-b[i])**2
    return Math.sqrt(sum/a.length)/255
  },[before,after].map(b=>b.toString('base64')))
}

module.exports=async function textures(page,root,prefix,timeout,screenshot,download){
  await page.evaluate(()=>{
    const redBlue={width:2,height:1,rgba:btoa(String.fromCharCode(255,0,0,255,0,0,255,128)),space:'linear',offset:[.5,0]}
    const graph=trogon.graph(g=>{
      // Shift from blue to red with a half-width texture transform.
      const uv=g.vec2(.75,.25),p=g.texture(14,uv)
      const mip=g.texture(14,uv,1),grad=g.textureGrad(14,uv,g.vec2(1,0),g.vec2(0,0))
      const size=g.textureSize(14)
      const pixel=g.texelFetch(14,g.subtract(size,1))
      const outside=g.texelFetch(14,size)
      const bound=g.texture('specularColor',uv)
      const correct=[
        [g.x(p),1],[g.z(mip),.5],[g.x(grad),.5],[g.x(bound),1],[g.z(pixel),1],
        [g.w(pixel),128/255],[g.w(outside),0],[g.x(g.textureSize(14,1)),1]
      ].map(([a,b])=>g.abs(g.subtract(a,b))).reduce((a,b)=>g.max(a,b))
      const bad=g.step(.012,correct)
      return {color:g.vec3(bad,g.invert(bad),0)}
    })
    trogon.render({textures:Array(15).fill(redBlue),meshes:[{kind:'box',unlit:true,graph,maps:{specularColor:0}}]})
  })
  const passed=await waitForPixel(page,timeout,(r,g,b)=>g>165&&r<48&&b<48)
  assert.equal(await page.locator('#textureSlot option').count(),15)
  assert.equal(await page.evaluate(()=>{
    let rejected=0
    for(const bad of [
      ()=>trogon.graph(g=>({color:g.xyz(g.texture(15,g.uv()))})),
      ()=>trogon.graph(g=>({color:g.xyz(g.texture('absent',g.uv()))})),
      ()=>trogon.render({meshes:[{kind:'sphere',graph:trogon.graph(g=>({color:g.xyz(g.texture(1,g.uv()))}))}]}),
      ()=>trogon.render({textures:[{src:'data:image/png;base64,AA=='}],meshes:[{kind:'box'}]})
    ])try{bad()}catch{rejected++}
    return rejected
  }),4)
  await page.selectOption('#study',{label:'Solstice'})
  await page.waitForFunction(()=>document.querySelector('#textureInfo').textContent==='512 × 256')
  await page.evaluate(()=>trogon.shaderTime(1))
  await page.locator('aside').evaluate(el=>el.scrollTop=0)
  await waitForPixel(page,timeout,(r,g,b)=>r>105&&r>b*1.1&&r>g*.95)
  await page.waitForTimeout(450)
  await screenshot('solstice')
  const crop=()=>page.screenshot({clip:{x:306,y:194,width:220,height:206},timeout})
  const before=await crop()
  const fallback=await download('save')
  const gltf=JSON.parse(fallback.subarray(20,20+fallback.readUInt32LE(12)))
  assert.equal(gltf.images.length,1)
  const hero=gltf.materials.find(m=>m.extras?.trogon?.graph)
  assert(hero.extras.trogon.graph.outputs.color>0)
  assert.equal(hero.extras.trogon.textures[0].index,hero.pbrMetallicRoughness.baseColorTexture.index)
  assert.deepEqual(gltf.scenes[0].extras.trogon.shaderInputs,{time:1,paused:true})
  await writeFile(join(root,'..',prefix+'-solstice.glb'),fallback)
  await page.selectOption('#scene','radio')
  assert(await page.isHidden('#shaderPanel'))
  await page.setInputFiles('#file',{name:'Solstice.glb',mimeType:'model/gltf-binary',buffer:fallback})
  await page.waitForFunction(()=>document.querySelector('#imported').textContent==='Solstice.glb',null,{timeout})
  assert.deepEqual(await page.evaluate(()=>trogon.shaderTime()),{seconds:1,paused:true})
  assert.equal(await page.textContent('#shaderPlay'),'Play')
  await waitForPixel(page,timeout,(r,g,b)=>r>105&&r>b*1.1&&r>g*.95)
  const restored=await crop()
  const rms=await frameError(page,before,restored)
  assert(rms<.005,'GLB shader mismatch '+rms)
  await page.evaluate(()=>trogon.shaderTime(4))
  await page.waitForTimeout(600)
  const moved=await frameError(page,restored,await crop())
  assert(moved>.01,'Reloaded shader did not respond to time '+moved)
  await page.selectOption('#study',{label:'Opal'})
  const tint=[.5,.0078125,.9375,1]
  await page.evaluate(v=>{trogon.uniform(1,v);trogon.shaderTime(3.25)},tint)
  const exports=page.locator('#exports')
  const open=await exports.evaluate(el=>el.open)
  if(!open)await exports.locator('summary').click()
  const json=await download('gltf')
  if(!open)await exports.locator('summary').click()
  assert.deepEqual(JSON.parse(json).scenes[0].extras.trogon.shaderInputs.uniforms[1],tint)
  await writeFile(join(root,'..',prefix+'-opal.gltf'),json)
  await page.selectOption('#scene','radio')
  await page.setInputFiles('#file',{name:'Opal.gltf',mimeType:'model/gltf+json',buffer:json})
  await page.waitForFunction(()=>document.querySelector('#imported').textContent==='Opal.gltf',null,{timeout})
  assert.deepEqual(await page.evaluate(()=>trogon.shaderTime()),{seconds:3.25,paused:true})
  assert.deepEqual(await page.evaluate(()=>trogon.uniform(1)),tint)
  assert.equal(await page.locator('#shaderSlot option').count(),4)
  console.log('Shader GLB frame RMS',rms,'after seek',moved,'glTF clock and uniforms restored')
  await page.selectOption('#study',{label:'Solstice'})
  await page.evaluate(()=>trogon.shaderTime(1))
  const image=await page.evaluate(()=>{
    const canvas=document.createElement('canvas')
    canvas.width=24;canvas.height=16
    const ctx=canvas.getContext('2d')
    ctx.fillStyle='#032bfa';ctx.fillRect(0,0,24,16)
    return canvas.toDataURL().split(',')[1]
  })
  await page.setInputFiles('#textureFile',{name:'blue.png',mimeType:'image/png',buffer:Buffer.from(image,'base64')})
  await page.waitForFunction(()=>document.querySelector('#textureInfo').textContent==='24 × 16')
  await page.selectOption('#textureFilter','nearest')
  await page.selectOption('#textureSpace','linear')
  const blue=await waitForPixel(page,timeout,(r,g,b)=>b>130&&b>1.25*r)
  const bytes=await download('saveStudy')
  const doc=JSON.parse(bytes)
  assert.equal(doc.textures[0].src,'data:image/png;base64,'+image)
  assert.equal(doc.textures[0].space,'linear')
  assert.equal(doc.textures[0].filter,'nearest')
  assert(doc.shaderPaused&&doc.shaderTime===1&&doc.meshes[0].graph.nodes.some(n=>n.op==='sample'))
  await writeFile(join(root,'..',prefix+'-solstice.scene'),bytes)
  await page.selectOption('#scene','radio')
  assert(await page.isHidden('#texturePanel'))
  await page.setInputFiles('#studyFile',{name:'edited.scene',mimeType:'application/json',buffer:bytes})
  await page.waitForFunction(()=>document.querySelector('#textureInfo').textContent==='24 × 16'&&!document.querySelector('#texturePanel').hidden)
  await waitForPixel(page,timeout,(r,g,b)=>b>130&&b>1.25*r)
  assert.deepEqual(await page.evaluate(()=>trogon.shaderTime()),{seconds:1,paused:true})
  assert.equal(await page.inputValue('#textureSpace'),'linear')
  assert.equal(await page.inputValue('#textureFilter'),'nearest')
  console.log('Texture sampling, image replacement and study reload passed',passed,blue)
}

module.exports.frameError=frameError
