// Interpolate four neighbouring views. The atlas has an orthographic
// projection for each cell. Its normal alpha stores signed relief.
var<private> picture_bend:vec4<f32>;
var<private> picture_pivot:vec4<f32>;
var<private> picture_a:vec4<f32>;
var<private> picture_b:vec4<f32>;
var<private> picture_mix:vec4<f32>;
var<private> picture_spin:vec4<f32>;

fn card_uv(cell:vec2<f32>,p:vec2<f32>,atlas:vec2<f32>)->vec2<f32>{
    return (cell+0.5+clamp(p,vec2<f32>(-0.98),vec2<f32>(0.98))*vec2<f32>(0.5,-0.5))/atlas;
}

fn impostor(raw:VSIn,view_proj:mat4x4<f32>)->VSIn {
    var out=raw;
    let rows = transpose(view_proj * model_of(raw));
    // The eye is the point all three rows send to zero. It is a direction
    // for an orthographic view, such as the sun's shadow maps.
    let x = rows[0];
    let y = rows[1];
    let w = rows[3];
    let eye = vec3<f32>(dot(x.yzw, cross(y.yzw, w.yzw)), -dot(x.xzw, cross(y.xzw, w.xzw)), dot(x.xyw, cross(y.xyw, w.xyw)));
    let scale = -dot(x.xyz, cross(y.xyz, w.xyz));
    var to_eye = eye * select(-1.0, 1.0, dot(rows[2].xyz, eye) > 0.0);
    if (any(w.xyz != vec3<f32>(0.0))) {
        to_eye = (eye - raw.pos * scale) * select(-1.0, 1.0, scale > 0.0);
    }
    let flags=u32(raw.uv.y);
    let layers=1u+((flags>>2u)&3u);
    let both=(flags&16u)!=0u;
    let below=both && to_eye.y<0.0;
    let page=(flags&3u)+select(0u,layers,below);
    let atlas=vec2<f32>(1.0,f32(layers*select(1u,2u,both)))*raw.uv.x;
    let flat=vec3<f32>(to_eye.x,select(max(to_eye.y,0.0),to_eye.y,both),to_eye.z);
    let p=flat.xz/max(abs(flat.x)+abs(flat.y)+abs(flat.z),1e-30);
    let views=raw.uv.x;
    let last=views-1.0;
    let grid=clamp((vec2<f32>(p.x+p.y,p.x-p.y)*0.5+0.5)*last,vec2<f32>(0.0),vec2<f32>(last));
    let base=min(floor(grid),vec2<f32>(last-1.0));
    let f=grid-base;
    picture_mix=vec4<f32>(1.0-f.x,f.x,1.0-f.x,f.x)*vec4<f32>(1.0-f.y,1.0-f.y,f.y,f.y);
    var facing=vec3<f32>(0.0,1.0,0.0);
    if dot(flat,flat)>1e-20 {facing=normalize(flat);}
    // Minimal rotation from the pole avoids an axis flip overhead.
    let pole=select(1.0,-1.0,below);
    let right=vec3<f32>(1.0,0.0,0.0)-facing.x/(1.0+abs(facing.y))*(facing+vec3<f32>(0.0,pole,0.0));
    let up=cross(facing,right);
    let plane=right*raw.normal.x+up*raw.normal.y;
    var coords:array<vec2<f32>,4>;
    var turns:array<f32,4>;
    var weights=array<f32,4>(picture_mix.x,picture_mix.y,picture_mix.z,picture_mix.w);
    var height=0.0;
    let branches=(flags&64u)!=0u;
    let relief_scale=vec2<f32>(select(1.0,0.5,branches),1.0);
    var branch=vec4<f32>(0.0);
    for(var i=0u;i<4u;i++){
        let cell=base+vec2<f32>(f32(i&1u),f32(i>>1u));
        let tile=cell+vec2<f32>(0.0,f32(page)*views);
        let q=cell/last*2.0-1.0;
        let ground=vec2<f32>(q.x+q.y,q.x-q.y)*0.5;
        let front=normalize(vec3<f32>(ground.x,pole*(1.0-abs(ground.x)-abs(ground.y)),ground.y));
        var axis=vec3<f32>(1.0,0.0,0.0);
        if abs(front.y)<0.9999{axis=normalize(vec3<f32>(front.z,0.0,-front.x));}
        let vertical=cross(front,axis);
        turns[i]=atan2(dot(axis,up),dot(axis,right));
        let point=vec2<f32>(dot(plane,axis),dot(plane,vertical));
        let z=2.0*textureSampleLevel(normal_tex,material_sampler,card_uv(tile,point,atlas)*relief_scale,0.0).a-1.0;
        let along=clamp((z-dot(plane,front))/max(0.5,dot(facing,front)),-1.0,1.0);
        coords[i]=card_uv(tile,point+along*vec2<f32>(dot(facing,axis),dot(facing,vertical)),atlas);
        height+=along*weights[i];
        if branches {
            let uv=coords[i]*relief_scale+vec2<f32>(0.5,0.0);
            branch+=textureSampleLevel(normal_tex,material_sampler,uv,0.0)*weights[i];
        }
    }
    picture_spin=vec4<f32>(turns[0],turns[1],turns[2],turns[3]);
    picture_a=vec4<f32>(coords[0],coords[1]);
    picture_b=vec4<f32>(coords[2],coords[3]);
    out.pos=raw.pos+(plane+height*facing)*raw.normal.z;
    picture_pivot=vec4<f32>(0.0);
    if branches {
        let b=material.wind_bend;
        picture_bend=vec4<f32>(branch.x*(b.x+b.y),0.0,branch.y*b.z,b.w);
        let anchor=raw.pos.xz+(2.0*branch.zw-1.0)*raw.normal.z;
        picture_pivot=vec4<f32>(anchor.x,out.pos.y,anchor.y,1.0);
    }
    out.normal=facing;
    out.tangent=vec4<f32>(right*raw.normal.z,1.0);
    out.uv=raw.normal.xy*0.5+0.5;
    return out;
}

fn picture_sample(tex:texture_2d<f32>,a:vec4<f32>,b:vec4<f32>,weights:vec4<f32>)->vec4<f32>{
    return weights.x*textureSample(tex,material_sampler,a.xy)+weights.y*textureSample(tex,material_sampler,a.zw)
         + weights.z*textureSample(tex,material_sampler,b.xy)+weights.w*textureSample(tex,material_sampler,b.zw);
}

fn turned_normal(uv:vec2<f32>,angle:f32)->vec3<f32>{
    let factor=f32(textureDimensions(base_color_tex,0).x)/f32(textureDimensions(normal_tex,0).x);
    let v=textureSample(normal_tex,material_sampler,uv*vec2<f32>(factor,1.0)).xyz-0.5;
    let turn=vec2<f32>(cos(angle),sin(angle));
    return vec3<f32>(v.x*turn+v.y*vec2<f32>(-turn.y,turn.x),v.z);
}

fn picture_normal(a:vec4<f32>,b:vec4<f32>,weights:vec4<f32>,spin:vec4<f32>)->vec4<f32>{
    let n=weights.x*turned_normal(a.xy,spin.x)+weights.y*turned_normal(a.zw,spin.y)
         +weights.z*turned_normal(b.xy,spin.z)+weights.w*turned_normal(b.zw,spin.w);
    return vec4<f32>(n+0.5,1.0);
}
