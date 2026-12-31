// Fluent graph construction produces the same serializable, one-based DAG
// accepted by Go. Values captured from a different graph are rejected.
globalThis.trogonShaderOps = [
  'parameter uniform time uv uv1 world normal geometric view vertex base_color emissive facing slope u v world_x world_y world_z surface_x surface_y surface_z base_r base_g base_b vertex_r vertex_g vertex_b ao normal_x normal_y height metallic_map roughness_map',
  'x y z w xy yz xz xyz normalize length noise2d invert square sin cos abs fract smoothstep sign floor ceil sqrt log exp saturate',
  'vec2 rotate2d dot cross reflect distance noise multiply add subtract divide power step min max mod atan2',
  'vec3 mix height_mix smoothstep_range clamp',
  'vec4'
].map(group=>group.split(' '))

globalThis.trogonMapRoles = Object.freeze([
  'base','metalRough','normal','emissive','occlusion','clearcoat','coatRoughness',
  'coatNormal','transmission','thickness','iridescence','filmThickness','sheenColor',
  'sheenRoughness','anisotropy','specular','specularColor'
])

globalThis.trogonGraph = build => buildShaderGraph(build,false)
globalThis.trogonVertexGraph = (build,options={}) => buildShaderGraph(build,true,options)

function buildShaderGraph(build,vertex,options) {
  const nodes=[], entries=new Map(), ids=new WeakMap(), ops={}
  const emit=node=>{
    const key=JSON.stringify(node)
    if(entries.has(key))return entries.get(key)
    if(nodes.length===128)throw new RangeError('Use at most 128 shader nodes')
    const ref=Object.freeze({})
    ids.set(ref,nodes.push(node))
    entries.set(key,ref)
    return ref
  }
  const id=value=>{
    if(typeof value==='number')value=ops.parameter(value)
    if(!ids.has(value))throw new TypeError('Use a number or an expression from this graph')
    return ids.get(value)
  }
  for(const [arity,names] of trogonShaderOps.entries()){
    for(const op of names)ops[op]=(...args)=>{
      if(args.length!==arity)throw new TypeError(op+' needs '+arity+' inputs')
      return emit(arity?{op,inputs:args.map(id)}:{op})
    }
  }
  ops.parameter=value=>{
    if(!Number.isFinite(value)||!Number.isFinite(Math.fround(value)))throw new TypeError('Expected a finite float')
    return emit({op:'parameter',value})
  }
  ops.uniform=value=>{
    if(!Number.isInteger(value)||value<0||value>=16)throw new RangeError('Uniform slots are numbered 0 to 15')
    return emit({op:'uniform',value})
  }
  const read=(op,slot,...args)=>{
    let value
    if(typeof slot==='string'){
      value=trogonMapRoles.indexOf(slot)
      if(value<0)throw new RangeError('Unknown material map '+slot)
    }else{
      if(!Number.isInteger(slot)||slot<0||slot>=15)throw new RangeError('Texture slots are numbered 0 to 14')
      value=trogonMapRoles.length+slot
    }
    return emit({op,value,inputs:args.map(id)})
  }
  ops.texture=(slot,uv,lod)=>lod===undefined?read('sample',slot,uv):read('sample_lod',slot,uv,lod)
  ops.textureGrad=(slot,uv,dx,dy)=>read('sample_grad',slot,uv,dx,dy)
  ops.textureSize=(slot,lod=0)=>read('texture_size',slot,lod)
  ops.texelFetch=(slot,xy,lod=0)=>read('texel_fetch',slot,xy,lod)
  // Expand bounded loops and matrix products into the same checked graph.
  ops.repeat=(count,value,step)=>{
    if(!Number.isInteger(count)||count<0||count>32)throw new RangeError('Use 0 to 32 iterations')
    for(let i=0;i<count;i++)value=step(value,i)
    return value
  }
  ops.transform3=(point,x,y,z)=>ops.vec3(ops.dot(point,x),ops.dot(point,y),ops.dot(point,z))
  if(vertex){
    ops.position=()=>emit({op:'position'})
    ops.texture=uv=>emit({op:'sample',inputs:[id(uv)]})
    const allowed='texture repeat transform3 rotate2d distance reflect floor ceil sign log exp step power mod atan2 smoothstep_range parameter uniform time position uv u v normal x y z w xy yz xz xyz vec2 vec3 vec4 length normalize dot cross add subtract multiply divide sin cos square abs fract invert min max mix clamp saturate smoothstep sqrt'.split(' ')
    const result=build(Object.freeze(Object.fromEntries(allowed.map(name=>[name,ops[name]]))))
    const targets=Array.isArray(result)?result:result.targets
    if(!Array.isArray(targets)||!targets.length||targets.length>16)throw new RangeError('Use 1 to 16 vertex targets')
    const graph={nodes,targets:targets.map(({offset,weight})=>({offset:id(offset),weight:id(weight)}))}
    if(result.normal!==undefined)graph.normal=id(result.normal)
    if(options.margin!==undefined){
      if(!Number.isFinite(options.margin)||options.margin<0||options.margin>10000)throw new RangeError('Invalid displacement margin')
      graph.margin=options.margin
    }
    if(options.texture)graph.texture=options.texture
    return graph
  }
  const outputs=Object.fromEntries(Object.entries(build(Object.freeze(ops))).map(([key,ref])=>[key,id(ref)]))
  if(!Object.keys(outputs).length)throw new TypeError('Choose a shader output')
  return {nodes,outputs}
}

// Editable examples are plain scene descriptions. Keep the factories lazy so
// opening the viewer never builds the larger instance fields.
globalThis.trogonStudies = (() => {
  const catalog = {}
  const add = (section, name, build) => {
    catalog[section] ??= {}
    catalog[section][name] = () => ({name, ...build()})
  }
  const {sin,cos,PI:p,sqrt}=Math
  const tau=2*p, row=(count,fn)=>Array.from({length:count},(_,i)=>fn(i,i/count))
  const red='#ee522c', ink='#1a3042', teal='#0f9695', gold='#ffb238', sky='#4470db', cream='#fff2cf', plum='#843768'
  const colors=[red,gold,teal,sky,plum]
  const mesh=(kind,color,position,scale,rotation,extra)=>({kind,color,position,scale,rotation,...extra})
  const box=(color,x,y,z,w,h,d,rotation)=>mesh('box',color,[x,y,z],[w,h,d],rotation)
  const ball=(color,x,y,z,d)=>mesh('sphere',color,[x,y,z],[d,d,d])
  const drum=(color,x,y,z,d,h,rotation)=>mesh('cylinder',color,[x,y,z],[d,h,d],rotation)
  const ring=(color,x,y,z,d,rotation)=>mesh('torus',color,[x,y,z],[d,d,d],rotation)
  const disc=[p/2,0,0]
  const scene=meshes=>({meshes})
  const range=(n,fn)=>scene(row(n,fn).flat())
  const rot=(i,n)=>tau*i/n
  const diagram=(name,f)=>add('Transforms',name,f)
  diagram('Local axes',()=>scene([box(red,1,0,0,2,.07,.07),box(teal,0,1,0,.07,2,.07),box(sky,0,0,1,.07,.07,2),ball(ink,0,0,0,.2)]))
  diagram('Translation',()=>range(5,i=>box(colors[i],i-2,i*.5,-i*.35,.8,.8,.8)))
  diagram('Nonuniform scale',()=>range(5,i=>mesh('sphere',teal,[i-2,0,0],[.75,.4+.42*i,.55])))
  diagram('Reflection',()=>range(2,i=>box(colors[i],i*1.3,0,0,i?-.65:.65,1.8,.4,[0,0,i?.54:-.54])))
  diagram('Pitch',()=>range(7,i=>box(sky,i*.7,0,0,.5,1.7,.15,[i*p/6,0,0])))
  diagram('Yaw',()=>range(7,i=>box(teal,i*.83,0,0,.72,1.4,.12,[0,i*p/6,0])))
  diagram('Roll',()=>range(9,i=>box(red,0,i*.25,-i*.2,2,.14,.14,[0,0,i*.33])))
  diagram('Compound rotation',()=>range(6,i=>box(colors[i%5],0,i*.36,0,1,.18,1,[i*.03,i*.36,i*.07])))
  diagram('Offset pivot',()=>range(11,(i,t)=>box(i?teal:red,cos(t*tau),sin(t*tau),0,1,.28,.22,[0,0,t*tau])))

  for(const [name,color,metallic,roughness,surface] of [
    ['Chalk',cream,0,.98],['Satin paint',teal,.08,.49],['Lacquer',red,.15,.53,{clearcoat:1,coatRoughness:.1}],
    ['Copper','#c37552',1,.22],['Silver','#e7e9f3',1,.14],['Hammered gold',gold,.94,.55],
    ['Brushed aluminum','#c0c7d2',1,.37,{anisotropy:.95}],['Cross-grain brass','#c89b53',.9,.35,{anisotropy:.88,anisotropyRotation:p/2}],
    ['Tinted glass','#79d7d7',0,.14,{ior:1.52,transmission:.88,thickness:.3}],
    ['Amber glass','#ffc785',0,.09,{ior:1.49,transmission:.9,thickness:.6,absorption:[.08,.8,2]}],
    ['Water','#dafaff',0,.08,{ior:1.33,transmission:1,thickness:.35}],
    ['Crystal','#ffffff',0,.08,{ior:2.1,transmission:1,thickness:.45,dispersion:.56}],
    ['Blue velvet',ink,0,.9,{sheenTint:[.25,.52,1],sheenRoughness:.9}],
    ['Silk',plum,.04,.55,{sheenTint:[1,.56,.9],sheenRoughness:.35,anisotropy:.4}],
    ['Soap film','#35436a',.45,.14,{iridescence:1,filmIOR:1.3,filmThickness:275}],
    ['Oil slick','#242326',.72,.27,{iridescence:.93,filmIOR:1.48,filmThickness:605}],
    ['Glazed porcelain',cream,.05,.67,{clearcoat:.8,coatRoughness:.24}],
    ['Pearl','#ead2cf',.19,.37,{iridescence:.4,filmThickness:365,clearcoat:.6}]
  ]) add('Materials',name,()=>scene([
    mesh('sphere',color,[0,.62,0],undefined,undefined,{metallic,roughness,surface}),
    drum(ink,0,0,0,1.34,.26), ...row(7,i=>box(i%2?ink:cream,(i-3)*.17,.65,-.62,.17,1,.06))
  ]))

  // Build one-based, topologically ordered pixel graphs.
  for(const [name,leaf,op,value] of [
    ['U ramp','u'],['V ramp','v'],['Normal X','surface_x','abs'],['Normal Y','surface_y','abs'],['Normal Z','surface_z','abs'],
    ['Fresnel rim','facing','invert'],['Soft horizon','slope','smoothstep'],['Facing power','facing','power',8],
    ['Latitude bands','v','sin',48],['Longitude bands','u','sin',100],
    ['World X stripes','world_x','sin',32],['World Y stripes','world_y','sin',32],['World Z stripes','world_z','sin',32],
    ['Half tone','facing','step',.7],['Squared slope','slope','square']
  ]) add('Shader nodes',name,()=>{
    const nodes=[{op:leaf}]
    if(value!==undefined)nodes.push({op:'parameter',value})
    if(op==='sin')nodes.push({op:'multiply',inputs:[1,2]},{op:'sin',inputs:[3]},{op:'abs',inputs:[4]})
    else if(op)nodes.push({op,inputs:value===undefined?[1]:op==='step'?[2,1]:[1,2]})
    const graph={nodes,outputs:{red:nodes.length,'glow.blue':nodes.length}}
    return scene([{kind:'sphere',color:'#322262',graph}])
  })

  // Use object-space directions on spheres to avoid seams at the poles.
  const swatches=[[.006,.06,.105,1],[.016,.74,.59,1],[.95,.81,.45,1],[1,.08,.033,1]]
  const live=(name,build,form='sphere',uniforms=swatches)=>add('Live shaders',name,()=>{
    const graph=trogonGraph(g=>build(g,i=>g.xyz(g.uniform(i))))
    const jewel={kind:form,name,color:ink,metallic:.18,roughness:.23,surface:{clearcoat:.6,coatRoughness:.15},graph,
      scale:[1.9,1.9,1.9],position:[0,form==='torus'?1.51:1.23,0],rotation:form==='torus'?[1.38,.16,-.2]:[0,0,0]}
    const base=(size,y,h,color,metallic)=>({...drum(color,0,y,0,size,h),name:'Plinth',roughness:.26,metallic})
    const pieces=[jewel,base(1.44,.01,.19,ink,.39),base(1.43,.119,.036,gold,.78),base(1.24,.173,.072,ink,.29)]
    if(form==='sphere')pieces.push({...ring(gold,0,.26,0,.68),metallic:.85,roughness:.21,name:'Collar'})
    if(form==='torus')pieces.push({...ball(gold,0,1.51,0,.96),name:'Core',metallic:.65,roughness:.24})
    pieces.push(base(1.45,-.083,.016,gold,.84))
    return {uniforms,meshes:pieces}
  })
  live('Opal', (g,palette)=>{
    const {multiply:mul,add,sin,cos,mix,smoothstep_range:r}=g
    const n=g.geometric(),t=mul(g.time(),.56),x=g.x(n),y=g.y(n),z=g.z(n)
    const warp=add(mul(sin(add(mul(x,4.1),t)),.36),mul(cos(add(mul(z,5.1),mul(t,1.6))),.27))
    const wave=add(mul(y,4.4),add(mul(warp,3.1),mul(x,1.6)))
    const layer=add(mul(wave,2.7),add(t,sin(add(mul(y,7),mul(t,-1.3)))))
    const bands=sin(layer),vein=r(.86,.99,cos(add(mul(layer,2),.52)))
    const base=mix(palette(0),palette(1),r(-.95,.74,bands))
    const shade=mix(base,palette(2),mul(vein,.9))
    return {color:mix(shade,palette(3),r(.61,.82,sin(add(wave,t)))),metallic:mul(.65,vein),roughness:mix(.15,.34,vein)}
  })
  live('Tidal enamel',(g,c)=>{
    const {add,multiply:m,sin,mix}=g
    const uv=g.rotate2d(g.xy(g.geometric()),m(g.time(),.25))
    const n=g.noise2d(add(m(uv,4.5),g.time()))
    const k=add(.5,m(.5,sin(add(m(n,9),m(g.y(uv),24)))))
    return {color:mix(c(0),c(1),k),glow:m(c(2),m(.22,g.power(k,6)))}
  },'torus')
  live('Solar wind',(g,c)=>{
    const {add,multiply:m,cos,mix}=g
    const point=g.xy(g.geometric()),t=g.time()
    const angle=g.atan2(g.y(point),g.x(point))
    const beam=cos(add(m(angle,9),add(m(g.length(point),16),t)))
    return {color:mix(c(2),c(3),g.smoothstep_range(-.9,.95,beam)),glow:m(c(3),m(.25,g.square(beam)))}
  },'torus')
  live('Orbiting highlight',(g,c)=>{
    const t=g.time(),light=g.normalize(g.vec3(g.sin(t),.24,g.cos(t)))
    const n=g.geometric(),edge=g.length(g.cross(n,light))
    const shine=g.saturate(g.dot(g.reflect(g.multiply(g.view(),-1),n),light))
    return {color:g.mix(c(3),c(0),edge),glow:g.multiply(c(2),g.power(shine,6))}
  })
  live('Agate',(g,c)=>{
    const point=g.xy(g.geometric()), drift=g.add(point,g.multiply(g.time(),.13))
    const nd=g.noise2d(g.multiply(drift,4))
    const radius=g.distance(point,g.vec2(.2,-.23))
    const band=g.fract(g.add(g.multiply(radius,7),g.multiply(nd,1.5)))
    return {color:g.mix(c(0),c(1),g.smoothstep(band)),roughness:g.mix(.13,.58,band)}
  },'sphere',[[.106,.006,.145,1],[1,.37,.276,1]])
  live('Flowing normals',(g,c)=>{
    const q=g.add(g.multiply(g.geometric(),11),g.time())
    const perturbed=g.add(g.normal(),g.multiply(.18,g.cos(q)))
    return {normal:g.normalize(perturbed),color:g.mix(c(1),c(0),g.facing()),roughness:.17,metallic:.55}
  })
  live('Contoured glass',(g,c)=>{
    const border=g.invert(g.facing()),t=g.time()
    const phase=g.mod(g.add(g.multiply(border,7),t),1)
    return {color:g.mix(c(0),c(1),phase),glow:g.multiply(c(2),g.multiply(.24,g.step(.94,phase))),film:.9,film_thickness:g.multiply(phase,740)}
  },'torus')
  live('Woven light',(g,c)=>{
    const uv=g.rotate2d(g.xy(g.geometric()),g.multiply(g.time(),.3))
    const w=g.cos(g.multiply(uv,35))
    const v=g.multiply(g.x(w),g.y(w)),j=g.smoothstep_range(-.23,.23,v)
    return {color:g.mix(c(0),c(2),j),roughness:g.mix(.2,.56,j),clearcoat:j}
  })

  const field=(name,w,h,fn)=>add('Instance fields',name,()=>range(w*h,i=>{
    const x=i%w-(w-1)/2,z=Math.floor(i/w)-(h-1)/2
    return fn(x,z,Math.hypot(x,z),i)
  }))
  field('Checkerboard',8,8,(x,z)=>box((x+z)%2?ink:cream,x,0,z,1,.18,1))
  field('Staircase',12,1,x=>box(teal,x,x*.38,0,.95,.37,3))
  field('Cross waves',24,24,(x,z)=>ball(sky,x,2*sin(x*.4)*cos(z*.4),z,.75))
  field('Ripple',21,21,(x,z,r)=>drum(teal,x,0,z,.95,4+3*cos(r*.72)))
  field('Pyramid',15,15,(x,z)=>box(gold,x,0,z,.98,16-2*Math.max(Math.abs(x),Math.abs(z)),.98))
  field('City blocks',15,11,(x,z,r,i)=>{const h=1+8*(.5+.5*sin(i*154.7))**3;return box(i%4?ink:sky,x,h/2,z,.79,h,.76)})
  field('Brick courses',8,6,(x,z)=>box(red,x*2+((z+2.5)%2),z,0,1.96,.95,.75))
  field('Studded panel',11,8,(x,z)=>drum((x+5)%2?red:gold,x,z,0,.9,1.4,disc))
  field('Canopy',19,19,(x,z,r)=>mesh('cone',r>7?teal:ink,[x,0,z],[1.1,5-r*.29,1.1]))
  field('Tilted tiles',12,12,(x,z,r)=>box(cream,x,sin(r),z,.96,.12,.96,[.24*x,.18*z,0]))
  field('Parabolic dish',18,18,(x,z,r)=>ball(plum,x,r*r/18,z,.92))
  field('Saddle',16,16,(x,z)=>box(sky,x,(x*x-z*z)/15,z,.93,.64,.93))
  const form=(name,f)=>add('Arrangements',name,f)
  form('Helix',()=>range(80,(i,t)=>ball(colors[i%5],cos(t*5*tau),t*5,sin(t*5*tau),.35)))
  form('Double helix',()=>range(30,(i,t)=>[ball(teal,cos(t*10),t*5,sin(t*10),.27),ball(red,-cos(t*10),t*5,-sin(t*10),.27),box(cream,0,t*5,0,2,.06,.06,[0,-t*10,0])]))
  form('Sunflower',()=>range(240,i=>ball(i<60?ink:gold,sqrt(i)*cos(i*2.4),sqrt(i)*sin(i*2.4),0,1.3)))
  form('Spiral steps',()=>range(32,(i,t)=>box(teal,cos(t*tau),i*.14,sin(t*tau),1.8,.13,.38,[0,-t*tau,0])))
  form('Great circles',()=>range(8,i=>ring(colors[i%5],0,0,0,2,[0,i*p/8,0])))
  form('Chain links',()=>range(8,i=>ring(gold,i*.75,0,0,1,i%2?disc:undefined)))
  form('Concentric rings',()=>range(6,i=>ring(colors[i%5],0,0,-i*.4,.6+i*.34)))
  form('Rosette',()=>range(10,(i,t)=>ring(i%2?red:gold,.6*cos(t*tau),.6*sin(t*tau),i*.02,.75)))
  form('Bucky sphere',()=>range(180,i=>{const y=1-2*(i+.5)/180,r=sqrt(1-y*y);return ball(teal,r*cos(i*2.4),y,r*sin(i*2.4),.19)}))
  form('Orbitals',()=>scene([ball(gold,0,0,0,1),...row(4,i=>ring(ink,0,0,0,1.75+i*.45,[.7,i*.75,0]))]))
  form('Tunnel',()=>range(18,i=>ring(colors[i%5],0,0,-i*.38,2)))
  form('Pinwheel',()=>range(6,(i,t)=>box(colors[i%5],cos(t*tau),sin(t*tau),0,1.8,.52,.1,[.45,0,t*tau])))

  const prop=(name,...parts)=>add('Objects',name,()=>scene(parts.flat()))
  prop('Toy train',box(red,0,.4,0,2,.6,.7),box(teal,-.6,1,0,.7,.85,.7),drum(ink,.57,.9,0,.24,.6),[-.66,.66].map(x=>drum(ink,x,0,0,.5,.94,disc)))
  prop('Pendant lamp',drum(ink,0,1,0,.055,2),mesh('cone',teal,[0,0,0],[1.5,.94,1.5]),ball(gold,0,-.45,0,.55))
  prop('Café table',drum(cream,0,1,0,2,.11),drum(ink,0,.5,0,.18,1),drum(ink,0,0,0,.94,.08))
  prop('Cup',drum(cream,0,.5,0,1,1),drum(ink,0,1,0,.87,.02),ring(cream,.5,.52,0,.5))
  prop('Lighthouse',drum(cream,0,1,0,.87,2),drum(red,0,1.3,0,.89,.35),drum(ink,0,2,0,1.2,.13),drum(gold,0,2.25,0,.62,.5),mesh('cone',red,[0,2.7,0],[1,.44,1]))
  prop('Pine',drum(ink,0,0,0,.32,1),row(3,i=>mesh('cone',teal,[0,.8+i*.6,0],[2-i*.4,1.6,2-i*.4])))
  prop('Buoy',ring(red,0,0,0,2,disc),drum(ink,0,.8,0,.09,1.6),ball(gold,0,1.65,0,.38))
  prop('Pocket camera',box(ink,0,0,0,2,1.3,.65),drum(sky,0,0,.37,1,.25,disc),ring(cream,0,0,.53,.72),box(red,.62,.7,0,.25,.12,.26))
  prop('Snow figure',ball(cream,0,0,0,1.5),ball(cream,0,1,0,1),[-.18,.18].map(x=>ball(ink,x,1.1,.45,.1)),drum(ink,0,1.55,0,.68,.45))
  prop('Marimba',row(9,i=>box(colors[i%5],i*.5,0,0,.45,.2,4-i*.3)),[-.7,.7].map(z=>box(ink,2,-.19,z,4.8,.16,.13)))
  prop('Clock',drum(cream,0,0,0,2,.2,disc),row(12,i=>box(ink,.83*sin(rot(i,12)),.83*cos(rot(i,12)),.12,.04,.13,.04,[0,0,-rot(i,12)])),box(red,.25,.25,.16,.065,.77,.06,[0,0,-p/4]),box(ink,-.2,0,.14,.5,.06,.05))
  prop('Stacking toy',drum(ink,0,.8,0,.17,1.8),row(5,i=>ring(colors[i],0,i*.31,0,1.6-i*.23,disc)),ball(gold,0,1.7,0,.32))
  prop('Bench',row(4,i=>box(gold,0,.5,i*.24,2.9,.12,.2)),[-1,1].map(x=>box(ink,x,.25,.35,.14,.5,.84)))
  prop('Gateway',[-1,1].map(x=>drum(cream,x,1,0,.4,2)),box(ink,0,2.1,0,2.75,.3,.6))
  prop('Abacus',[-1,1].map(x=>box(red,x,0,0,.16,2,.16)),row(4,i=>drum(ink,0,i*.5-.75,0,.055,2,[0,0,p/2])),row(16,i=>ball(colors[i%5],(i%4)*.35-.7,Math.floor(i/4)*.5-.75,0,.3)))
  prop('Planet',ball(sky,0,0,0,1.95),ring(gold,0,0,0,2.7,[1.3,0,.4]),ball(cream,1.95,.64,.3,.36))
  const fx=(name,options)=>add('Screen effects',name,()=>({...options,meshes:[
    box(ink,0,-.16,0,5,.23,4),
    ball(red,-.75,.5,.15,1),ball(cream,.2,.55,-.35,1.1),
    ring(teal,.96,.44,.4,.86),box(gold,.4,.18,.8,.42,.42,.42)
  ]}))
  fx('Unprocessed',{})
  fx('Subtle bloom',{bloom:.13})
  fx('Fog and shafts',{fogDensity:.08})
  fx('Contact shading',{occlusion:1})
  fx('Shallow focus',{focusDistance:8,defocusPixels:10,vignette:.25})
  fx('Polished floor',{reflections:.21})
  fx('Camera motion',{motionBlur:.75,vignette:.2})
  fx('Glow and contact',{bloom:.23,occlusion:1.4})
  fx('Glow and reflection',{bloom:.16,reflections:.26})
  fx('Combined passes',{bloom:.22,occlusion:1.1,reflections:.27})
  // Small self-contained source images keep the studies portable. The
  // gallery generator also runs in Node, so this uses plain RGBA8 arrays.
  const pixels=(width,height,pixel,opts={})=>{
    const bytes=new Uint8ClampedArray(width*height*4)
    for(let j=0;j<height;j++)for(let i=0;i<width;i++){
      const rgb=[0,0,0]
      const steps=width>=96?2:1
      for(let y=0;y<steps;y++)for(let x=0;x<steps;x++){
        const sample=pixel((i+(x+.5)/steps)/width,(j+(y+.5)/steps)/height,i,j)
        for(let c=0;c<3;c++)rgb[c]+=sample[c]/(steps*steps)
      }
      bytes.set([...rgb,255],4*(j*width+i))
    }
    let binary=''
    for(let i=0;i<bytes.length;i+=8192)binary+=String.fromCharCode(...bytes.subarray(i,i+8192))
    return {width,height,rgba:btoa(binary),...opts}
  }
  const sunset=(w=512,h=256)=>pixels(w,h,(u,v,i,j)=>{
    const x=((u+.44)%1-.5)*2, y=v-.394, r=Math.hypot(x,y), a=Math.atan2(y,x)
    const stripe=(width,offset)=>Math.abs(v-offset)<width
    const ripples=sin(7*p*x+10*sin(v*54))*.006
    const sky=[255,67+200*v,29+123*v],sun=[255,242,169],foam=[244,230,163]
    let rgb=sky
    if(r<.192&&cos(32*a)>.85)rgb=[255,167,73]
    if(Math.abs(r-.106)<.002||Math.abs(r-.118)<.002||r<.083)rgb=sun
    if(v<.36&&r>.14&&((j*37+i*79)%773)<1)rgb=sun
    if(v>.435+.044*sin(x*6*p)+.035*cos(x*10*p+2))rgb=[197,65,49]
    if(v>.462+.060*sin(x*4*p+1)+.02*sin(x*10*p))rgb=[124,45,55]
    if(v>.47-.065*sin(x*4*p-1.32)+.02*cos(x*13*p))rgb=[29,56,75]
    if(v>.51){
      rgb=[19,142,146]
      if(v>.544+sin(x*5*p)*.022)rgb=[9,101,126]
      if(v>.596+sin(x*6*p+2)*.026)rgb=[6,62,89]
      if(v>.668+cos(x*4*p)*.034)rgb=[7,37,65]
      const band=(v-.51)*55
      if(Math.abs(x+ripples*3)<.086-(v-.51)*.32&&band%1<.28&&v<.77)rgb=foam
      if(sin(v*180+2*sin(x*4*p))>.94&&sin(x*14*p+v*11)>.12)rgb=[27,190,173]
      if(stripe(.002,.513))rgb=sun
    }
    if(stripe(.004,.233)||stripe(.002,.244)||stripe(.005,.777)||stripe(.002,.764))rgb=foam
    if(v<.216||v>.79)rgb=[8,45,67]
    return rgb
  },{wrapT:'clamp'})
  const textile=()=>pixels(96,96,(u,v)=>{
    const x=u*2-1,y=v*2-1
    const loop=Math.abs(Math.hypot(x,y)-.68)
    const corner=Math.abs(Math.hypot(1-Math.abs(x),1-Math.abs(y))-.72)
    if(loop<.046||corner<.046)return [254,217,142]
    if(loop<.22&&x*y>0)return [248,77,44]
    if(corner<.21)return [16,168,140]
    if(Math.hypot(x,y)<.22)return [255,166,33]
    return [16,35,71]
  })
  const printed=(name,make,build,form='sphere',maps)=>add('Texture shaders',name,()=>{
    const sculpture=trogonStudies['Live shaders'][form==='torus'?'Solar wind':'Opal']()
    const hero=sculpture.meshes[0]
    // Retain the artwork in standard GLB viewers as a static base map.
    Object.assign(hero,{name,color:'#ffffff',graph:trogonGraph(build),maps:{base:0,...maps},roughness:.34,metallic:.07})
    return {textures:make(),meshes:sculpture.meshes}
  })
  printed('Solstice',()=>[sunset()],g=>{
    const {add,multiply:m,sin}=g
    const t=g.time(),water=g.smoothstep_range(.505,.555,g.v())
    const wave=m(water,m(.0035,sin(add(m(g.v(),145),m(t,2.1)))))
    const travel=add(m(.047,sin(m(t,.4))),wave)
    const rgb=g.xyz(g.texture(0,add(g.uv(),g.vec2(travel,0))))
    return {color:rgb,glow:m(rgb,.09),roughness:g.mix(.39,.21,water)}
  })
  printed('Brocade',()=>[textile()],g=>{
    const uv=g.add(g.multiply(g.uv(),g.vec2(12,4)),g.vec2(g.multiply(g.time(),.26),0))
    return {color:g.xyz(g.texture('base',uv))}
  },'torus')
  printed('Pixel coast',()=>[sunset(64,32)],g=>{
    const uv=g.fract(g.add(g.uv(),g.vec2(g.multiply(.019,g.time()),0)))
    const cell=g.multiply(uv,g.textureSize(0))
    const edge=g.abs(g.subtract(g.fract(cell),.5))
    const border=g.smoothstep_range(.42,.5,g.max(g.x(edge),g.y(edge)))
    return {color:g.mix(g.xyz(g.texelFetch(0,g.floor(cell))),g.vec3(.014,.03,.07),border)}
  })
  printed('Focus bands',()=>[textile()],g=>{
    const focus=g.add(.5,g.multiply(.29,g.sin(g.time())))
    const level=g.multiply(5,g.smoothstep_range(.06,.34,g.abs(g.subtract(g.v(),focus))))
    return {color:g.xyz(g.texture(0,g.multiply(g.uv(),g.vec2(9,5)),level))}
  })
  printed('Silk ribbon',()=>[textile()],g=>{
    const uv=g.add(g.multiply(g.uv(),g.vec2(12,4)),g.multiply(g.time(),.19))
    const flow=g.add(uv,g.multiply(.22,g.sin(g.multiply(g.y(uv),5))))
    return {color:g.xyz(g.textureGrad(0,flow,g.vec2(.015,0),g.vec2(0,.015)))}
  },'torus')
  printed('Inlaid lacquer',()=>[sunset(),{...textile(),scale:[8,4]}],g=>{
    const scene=g.xyz(g.texture(0,g.uv()))
    const detail=g.xyz(g.texture('specularColor',g.uv()))
    const edge=g.smoothstep_range(.13,.14,g.abs(g.subtract(g.v(),.477)))
    return {color:g.mix(scene,detail,edge),metallic:g.multiply(edge,.46)}
  },'sphere',{specularColor:1})
  // Spatial offsets and time coefficients form travelling waves. The
  // first column stays fixed to the pole at every clock and wind speed.
  add('Vertex graphs','Trade winds',()=>{
    const cloth=trogonVertexGraph(g=>{
      const {u,v,add,multiply:m,sin,cos,vec3}=g
      const wind=g.uniform(0),amplitude=g.x(wind),t=m(g.time(),g.y(wind))
      const wave=(phase,time,height,lift)=>{
        const x=m(u(),height),y=m(g.square(u()),lift)
        return [
          {offset:vec3(0,m(y,cos(phase)),m(x,sin(phase))),weight:m(amplitude,cos(time))},
          {offset:vec3(0,m(y,sin(phase)),m(m(-1,x),cos(phase))),weight:m(amplitude,sin(time))}
        ]
      }
      return [
        ...wave(add(m(u(),8),m(v(),1.4)),t,.28,.074),
        ...wave(add(m(u(),15),m(v(),-2.8)),m(t,1.8),.083,.024),
        {offset:vec3(m(-.05,g.square(u())),m(-.08,g.square(u())),0),weight:1}
      ]
    })
    const flag=pixels(512,320,(u,v)=>{
      const navy=[10,42,67],teal=[10,126,142],foam=[255,235,175],sun=[255,167,51]
      const x=(u-.55)*1.6,y=v-.43,r=Math.hypot(x,y),a=Math.atan2(y,x)
      let c=[224,67,38]
      if(r<.255)c=sun
      if(r<.175)c=foam
      if(r>.275&&r<.42&&cos(a*24)>.76)c=sun
      if(v>.55+.03*sin(u*27))c=navy
      for(let j=0;j<4;j++){
        const w=.61+j*.094+.038*sin(u*22+j*1.65)
        if(v>w)c=j%2?navy:teal
        if(Math.abs(v-w)<.009)c=foam
      }
      const hem=Math.min(u*1.6,(1-u)*1.6,v,1-v)
      if(hem<.027)c=navy
      if(hem<.039&&hem>.027)c=foam
      if(u<.028)c=foam
      return c
    },{wrapS:'clamp',wrapT:'clamp',scale:[1,-1],offset:[0,1]})
    const x=-1.41,brass={metallic:.62,roughness:.27}
    const trim=(y,d,h)=>({...drum('#db9b42',x,y,0,d,h),...brass})
    return {textures:[flag],uniforms:[[1,3.2,0,0]],meshes:[
      {name:'Silk',kind:'plane',doubleSided:true,color:'#ffffff',maps:{base:0},position:[.04,1.87,0],scale:[2.84,1.74,1],roughness:.72,vertexGraph:cloth},
      drum(ink,x,1.52,0,.062,2.92),trim(2.945,.106,.105),{...ball(gold,x,3.065,0,.176),...brass},
      trim(2.7,.104,.074),trim(1.04,.104,.074),trim(.34,.13,.34),
      ...[1.04,2.7].map(y=>({...box(gold,x+.042,y,.006,.13,.036,.05),...brass})),
      drum(ink,x,.075,0,.81,.15),trim(.159,.805,.029),drum(ink,x,.213,0,.54,.08),trim(.262,.505,.022)
    ]}
  })
  add('Vertex graphs','Sea anemone',()=>{
    const sculpture=trogonStudies['Live shaders'].Opal()
    const top=sculpture.meshes[0]
    top.name='Sea anemone'
    top.color='#ed5a2b'
    top.graph=trogonGraph(g=>({color:g.mix(g.vec3(.035,.028,.18),g.vec3(1,.42,.09),g.saturate(g.add(.52,g.y(g.normal()))))}))
    top.vertexGraph=trogonVertexGraph(g=>{
      const {multiply:m,sin,cos,normal}=g
      const n=normal(),p=g.position(),k=m(g.y(p),17),t=m(g.time(),2)
      const petals=g.square(cos(m(6.283185,g.multiply(g.u(),6))))
      const r=m(.104,m(petals,g.invert(g.square(g.y(n)))))
      return [
        {offset:m(n,m(r,cos(k))),weight:sin(t)},
        {offset:m(n,m(r,sin(k))),weight:cos(t)},
        {offset:m(n,r),weight:g.x(g.uniform(0))}
      ]
    })
    return {meshes:sculpture.meshes,uniforms:[[1,0,0,0]]}
  })
  add('Vertex graphs','Wave loom',()=>{
    const vertexGraph=trogonVertexGraph(g=>{
      const {multiply:m,sin,cos,vec3}=g
      const x=g.x(g.position()),phase=m(x,4.8),t=m(g.time(),2.5)
      const amp=m(.52,g.invert(g.square(m(x,.5))))
      return [
        {offset:vec3(0,m(amp,sin(phase)),0),weight:cos(t)},
        {offset:vec3(0,m(amp,cos(phase)),0),weight:sin(t)}
      ]
    })
    return scene(row(23,(i,t)=>({kind:'lineStrip',color:[teal,sky,cream,gold,red][Math.floor(t*5)],lineWidth:3.5,
      positions:row(121,j=>[j/30-2,0,0]),position:[0,(t-.5)*2.5,0],rotation:[(t-.5)*4,0,0],vertexGraph})))
  })
  add('Vertex graphs','Tidal lens',()=>{
    const vertexGraph=trogonVertexGraph(g=>{
      const {add,multiply:m,sin,cos,vec3}=g
      const settings=g.uniform(0),time=m(g.time(),g.y(settings))
      const x=g.x(g.position()),y=g.y(g.position())
      const waves=g.repeat(4,vec3(0,0,0),(sum,i)=>{
        const angle=.73+i*1.92
        const freq=m(g.x(settings),1+i*.33)
        const kx=m(freq,Math.cos(angle)),ky=m(freq,Math.sin(angle))
        const phase=add(add(m(x,kx),m(y,ky)),m(time,i+1))
        const size=m(g.z(settings),.044/(1+i*.56))
        const slope=m(-1,m(size,cos(phase)))
        return add(sum,vec3(m(kx,slope),m(ky,slope),m(size,sin(phase))))
      })
      return {targets:[{offset:vec3(0,0,g.z(waves)),weight:1}],normal:vec3(g.x(waves),g.y(waves),1)}
    },{margin:1})
    return {uniforms:[[17,1.5707963,1,0]],meshes:[
      {kind:'plane',name:'Ripples',doubleSided:true,color:'#15b9b7',metallic:.48,roughness:.21,vertexGraph,
        position:[0,.44,0],scale:[3.3,3.3,3.3],rotation:[-1.2,.06,-.33]},
      ...[-1,1].flatMap(sign=>[box(gold,sign*1.85,-.53,0,.028,.14,3.72),box(gold,0,-.53,sign*1.85,3.72,.14,.028)]),
      box(ink,0,-.64,0,3.78,.18,3.78)
    ]}
  })
  add('Vertex graphs','Pulse garden',()=>{
    const sculpture=trogonStudies['Live shaders'].Opal()
    const top=sculpture.meshes[0]
    delete top.graph
    top.color='#ff7945'
    const texture={width:4,height:1,rgba:'/////yAgIP+ZmZn/ICAg/w=='}
    top.vertexGraph=trogonVertexGraph(g=>{
      const {multiply:m,add,vec3}=g
      const t=m(.25,g.time())
      const n=g.normal(),uv=g.rotate2d(g.xy(n),t)
      const pixel=g.texture(g.vec2(g.fract(g.x(add(m(uv,6),t))),.5))
      const pulse=g.square(g.cos(add(m(g.y(n),15),m(t,6.283185))))
      const dir=g.transform3(n,vec3(1,.16,0),vec3(-.16,1,0),vec3(0,0,1))
      return [{offset:m(dir,m(g.x(pixel),pulse)),weight:g.x(g.uniform(0))}]
    },{margin:.6,texture})
    return {uniforms:[[.122,0,0,0]],meshes:sculpture.meshes}
  })
  add('Typography','Greetings',()=>{
    const sign=(text,x,y,color,size)=>({kind:'text',text,name:text,bold:true,depth:.095,color,
      position:[x,y,.1],scale:[size,size,size],metallic:.23,roughness:.32})
    return scene([
      sign('Olá',-.82,.57,'#f7ba51',1.01),
      sign('مرحبا',-.95,-.39,'#fff4de',.78),
      sign('नमस्ते',-.88,-1.35,'#43d9bd',.86),
      box('#15374c',0,0,0,2.88,3.48,.17),
      box('#d88b3e',0,0,-.12,2.96,3.56,.07),
      ...[-1,1].flatMap(x=>[-1,1].map(y=>({...ball(gold,x*1.29,y*1.58,.093,.085),metallic:.62})))
    ])
  })
  return catalog
})()
