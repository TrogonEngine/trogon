// Sparse authored spectra. Camera and photon launches use the same slots.
fn source_spectrum(table:u32,slot:u32,nm:f32)->f32{
    if nm==0.0 || table==0u || slot>=rt_out[table] {return 1.0;}
    let offset=rt_out[table+18u+slot];
    if offset==0u {return 1.0;}
    let x=clamp((nm-400.0)*0.05,0.0,15.0);
    let i=min(u32(x),14u);
    let at=table+offset+i;
    return mix(bitcast<f32>(rt_out[at]),bitcast<f32>(rt_out[at+1u]),x-f32(i));
}

// Power-weighted triangle and cube distributions share the strip buffer.
// Both searches take the first CDF value strictly greater than the draw.
fn source_scalar(at:u32)->f32{return bitcast<f32>(rt_out[at]);}
// One record per triangle. Fetch the same live object-space positions as
// intersection, including GPU skinning, morphs, wind and cloth.
struct SourceFace { a:vec3<f32>, b:vec3<f32>, c:vec3<f32>, };
fn source_face(k:u32)->SourceFace{
    let m=rt_instances[rt_out[k+1u]];
    let t=3u*rt_out[k+2u];
    let x=cross(m.inv1.xyz,m.inv2.xyz);
    let det=dot(m.inv0.xyz,x);
    let world=mat3x3<f32>(x,cross(m.inv2.xyz,m.inv0.xyz),cross(m.inv0.xyz,m.inv1.xyz))*(1.0/det);
    let offset=vec3<f32>(m.inv0.w,m.inv1.w,m.inv2.w);
    return SourceFace(world*(blas_tris[t].xyz-offset),world*(blas_tris[t+1u].xyz-offset),world*(blas_tris[t+2u].xyz-offset));
}
fn source_bin(base:u32,count:u32,stride:u32,u:f32)->u32{
    var lo=0u;
    var hi=count-1u;
    while lo<hi {
        let mid=(lo+hi)/2u;
        if u<source_scalar(base+stride*mid){hi=mid;}else{lo=mid+1u;}
    }
    return lo;
}
fn source_mass(base:u32,i:u32,stride:u32)->f32{
    var before=0.0;
    if i>0u {before=source_scalar(base+(i-1u)*stride);}
    return source_scalar(base+i*stride)-before;
}
fn source_triangle(base:u32,i:u32,u:vec2<f32>)->vec3<f32>{
    let face=source_face(base+i*3u);
    return mix(face.a,mix(face.b,face.c,u.y),sqrt(u.x));
}
fn source_find(base:u32,count:u32,h:Hit)->u32 {
    var lo=0u;
    var hi=count;
    while lo<hi {
        let mid=(lo+hi)/2u;
        let k=base+3u*mid;
        let slot=rt_out[k+1u];
        let tri=rt_out[k+2u];
        if slot==h.inst && tri==h.tri {return mid;}
        if slot<h.inst || (slot==h.inst && tri<h.tri) {lo=mid+1u;}else{hi=mid;}
    }
    return count;
}
fn source_pdf(base:u32,i:u32,dir:vec3<f32>,distance:f32)->f32{
    let face=source_face(base+i*3u);
    let twice=cross(face.b-face.a,face.c-face.a);
    return 2.0*source_mass(base,i,3u)*distance*distance/max(1e-20,abs(dot(twice,dir)));
}

fn source_sky(base:u32,n:u32,luck:f32,u:vec2<f32>)->vec3<f32>{
    let pixel=source_bin(base,6u*n*n,1u,luck);
    let face=pixel/(n*n);
    let uv=2.0*(vec2<f32>(f32(pixel%n),f32(pixel/n%n))+u)/f32(n)-1.0;
    if face==0u {return normalize(vec3<f32>(1.0,-uv.y,-uv.x));}
    if face==1u {return normalize(vec3<f32>(-1.0,-uv.y,uv.x));}
    if face==2u {return normalize(vec3<f32>(uv.x,1.0,uv.y));}
    if face==3u {return normalize(vec3<f32>(uv.x,-1.0,-uv.y));}
    if face==4u {return normalize(vec3<f32>(uv.x,-uv.y,1.0));}
    return normalize(vec3<f32>(-uv.x,-uv.y,-1.0));
}
fn source_sky_pdf(base:u32,n:u32,d:vec3<f32>)->f32{
    let a=abs(d);
    let m=max(max(a.x,a.y),a.z);
    var face=select(5u,4u,d.z>0.0);
    var uv=vec2<f32>(sign(d.z)*d.x,-d.y);
    if a.x==m {
        face=select(1u,0u,d.x>0.0);
        uv=vec2<f32>(-sign(d.x)*d.z,-d.y);
    }else if a.y==m {
        face=select(3u,2u,d.y>0.0);
        uv=vec2<f32>(d.x,sign(d.y)*d.z);
    }
    let pixel=vec2<u32>(clamp((uv/m+1.0)*0.5*f32(n),vec2<f32>(0.0),vec2<f32>(f32(n-1u))));
    let i=(face*n+pixel.y)*n+pixel.x;
    return source_mass(base,i,1u)*f32(n*n)*0.25/(m*m*m);
}

// One sample of the mixture. A selected triangle estimates only its
// emitted light. Other terms (including intervening fog and occluders)
// are carried by the cosine and sky proposals. Store their density
// relative to the mesh technique for the complementary hit weight.
struct SourceRay {
    dir:vec3<f32>,
    weight:f32,
    triangle:u32,
    regular:f32,
};
fn source_sample(table:u32,start:vec3<f32>,normal:vec3<f32>,cosine:vec3<f32>,pick:vec2<f32>,u:vec2<f32>)->SourceRay{
    let count=rt_out[table];
    let n=rt_out[table+1u];
    let base=table+2u;
    let sky=base+3u*count;
    let pm=select(0.0,select(0.75,0.375,n>0u),count>0u);
    let ps=select(0.0,select(0.75,0.375,count>0u),n>0u);
    var d=cosine;
    var mesh=0.0;
    var chosen=0u;
    if pick.x<pm {
        let i=source_bin(base,count,3u,pick.y);
        let beam=source_triangle(base,i,u)-start;
        let distance=length(beam);
        if distance<=0.00001 {return SourceRay(cosine,0.0,0u,0.0);}
        d=beam/distance;
        mesh=pm*source_pdf(base,i,d,distance);
        chosen=base+3u*i;
    }else if pick.x<pm+ps {
        d=source_sky(sky,n,pick.y,u);
    }
    let bsdf=max(0.0,dot(normal,d))*0.318309886;
    var regular=(1.0-pm-ps)*bsdf;
    if n>0u {regular+=ps*source_sky_pdf(sky,n,d);}
    return SourceRay(d,bsdf/max(1e-20,regular+mesh),chosen,regular/max(pm,1e-20));
}
