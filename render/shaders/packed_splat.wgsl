#include "word_texture.wgsl"

fn ply(i:u32)->u32 { return packed_word(look_texture,i); }
fn ply_range(base:u32, t:vec3<f32>)->vec3<f32>{
    let a=bitcast<vec3<f32>>(vec3<u32>(ply(base),ply(base+1u),ply(base+2u)));
    let b=bitcast<vec3<f32>>(vec3<u32>(ply(base+3u),ply(base+4u),ply(base+5u)));
    return mix(a,b,t);
}
fn ply_unit(v:u32)->vec3<f32>{
    return vec3<f32>(f32(v>>21u),f32((v>>11u)&1023u),f32(v&2047u))/vec3<f32>(2047.0,1023.0,2047.0);
}
fn ply_rotate(q:vec4<f32>,v:vec3<f32>)->vec3<f32>{
    return v+2.0*cross(q.yzw,cross(q.yzw,v)+q.x*v);
}
fn ply_rotation(bits:u32)->vec4<f32>{
    let v=(vec3<f32>(vec3<u32>((bits>>20u)&1023u,(bits>>10u)&1023u,bits&1023u))/1023.0-0.5)*1.414213562;
    let w=sqrt(max(0.0,1.0-dot(v,v)));
    switch bits>>30u {
        case 0u: {return vec4<f32>(w,v);}
        case 1u: {return vec4<f32>(v.x,w,v.yz);}
        case 2u: {return vec4<f32>(v.xy,w,v.z);}
        default: {return vec4<f32>(v,w);}
    }
}
fn ply_coeff(i:u32)->f32{
    return f32((ply(i/4u)>>((i%4u)*8u))&255u)*(8.0/255.0)-4.0;
}
fn ply_colour(idx:u32,base:u32,dc:vec3<f32>,p:vec3<f32>)->vec3<f32>{
    var rgb=dc;
    let n=ply(2u)/3u;
    let ray=select(p-frame.camera_pos.xyz,-vec3<f32>(frame.view[0].z,frame.view[1].z,frame.view[2].z),frame.proj[3].w!=0.0);
    if n>0u && dot(ray,ray)>0.0 {
        let d=normalize(ray);
        let x=d.x; let y=d.y; let z=d.z;
        let xx=x*x; let yy=y*y; let zz=z*z;
        var b:array<f32,15>;
        b[0]=-0.488602512*y; b[1]=0.488602512*z; b[2]=-0.488602512*x;
        b[3]=1.092548431*x*y; b[4]=-1.092548431*y*z;
        b[5]=0.3153915653*(3.0*zz-1.0); b[6]=-1.092548431*x*z;
        b[7]=0.5462742153*(xx-yy); b[8]=-0.5900435899*y*(3.0*xx-yy);
        b[9]=2.890611443*x*y*z; b[10]=-0.4570457995*y*(5.0*zz-1.0);
        b[11]=0.3731763326*z*(5.0*zz-3.0); b[12]=-0.4570457995*x*(5.0*zz-1.0);
        b[13]=1.445305721*z*(xx-yy); b[14]=-0.5900435899*x*(xx-3.0*yy);
        let start=base*4u+16u*ply(3u)+3u*n*idx;
        for(var j=0u;j<min(n,15u);j++){
            let a=start+j;
            rgb+=b[j]*vec3<f32>(ply_coeff(a),ply_coeff(a+n),ply_coeff(a+2u*n));
        }
    }
    rgb=max(rgb,vec3<f32>(0.0));
    return select(pow((rgb+0.055)/1.055,vec3<f32>(2.4)),rgb/12.92,rgb<=vec3<f32>(0.04045));
}
