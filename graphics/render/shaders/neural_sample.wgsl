#include "word_texture.wgsl"
#include "neural_math.wgsl"

// Layout from neuraltexture.Compress. Header 5 words, eight weight rows
// of 16 packed RGBA values each, then 4 words per 4x4 latent block.

fn neural_stride(size:vec2<u32>,flags:u32)->u32{
    let blocks=(size+3u)/4u;
    let pages=(size+31u)/32u;
    return select(blocks.x*blocks.y*4u,pages.x*pages.y,(flags&65536u)!=0u);
}

#ifdef NEURAL_QUAD
var<private> neural_position: vec2<u32>;

// Distribute four latent words and four decoder rows across a 2×2
// fragment quad. No lane relies on a neighbour until every lane has
// agreed on the footprint, including helper lanes at primitive edges.
fn neural_quad(model:texture_2d<f32>,base:u32,flags:u32,uv:vec2<f32>,size:vec2<u32>,magnified:bool)->vec4<f32>{
    let pos=fract(uv)*vec2<f32>(size)-0.5;
    let a=vec2<u32>(vec2<i32>(floor(pos))+vec2<i32>(size))%size;
    let lane=(neural_position.x&1u)|((neural_position.y&1u)<<1u);
    let key=select(0xffffffffu,((a.y*size.x+a.x)<<2u)|lane,magnified);
    let first=quadBroadcast(key,0u);
    let right=quadBroadcast(key,1u);
    let down=quadBroadcast(key,2u);
    let last=quadBroadcast(key,3u);
    // Alternate quad layouts and coarse shading fall back to scalar.
    if (first&3u)!=0u || first+1u!=right || first+2u!=down || first+3u!=last {
        return vec4<f32>(-1.0);
    }
    let q=(a+vec2<u32>(lane%2u,lane/2u))%size;
    let at=base+133u+4u*(q.y/4u*((size.x+3u)/4u)+q.x/4u);
    var center:vec4<i32>;
    var scale:vec4<i32>;
    var z0:vec4<i32>;
    var z1:vec4<i32>;
    if all(a%4u<vec2<u32>(3u)) && all(a+1u<size) {
        let word=packed_word(model,at+lane);
        center=bytes4(quadBroadcast(word,0u));
        scale=bytes4(quadBroadcast(word,1u));
        z0=signed4(quadBroadcast(word,2u));
        z1=signed4(quadBroadcast(word,3u));
    } else {
        // At block and repeat seams, reconstruct one corner per lane
        // from its own block, then share the four decoded texels.
        center=bytes4(packed_word(model,at));
        scale=bytes4(packed_word(model,at+1u));
        z0=signed4(packed_word(model,at+2u));
        z1=signed4(packed_word(model,at+3u));
    }
    let pixel=base+5u+(q.y%4u)*4u+q.x%4u;
    var sum=vec4<i32>(0);
    for(var k=0u;k<4u;k++){
        sum+=signed4(packed_word(model,pixel+k*16u))*z0[k]
            +signed4(packed_word(model,pixel+k*16u+64u))*z1[k];
    }
    let value=neural_finish(center,scale,sum,flags);
    let f=fract(pos);
    return mix(mix(vec4<f32>(quadBroadcast(value.x,0u),quadBroadcast(value.y,0u),quadBroadcast(value.z,0u),quadBroadcast(value.w,0u)),vec4<f32>(quadBroadcast(value.x,1u),quadBroadcast(value.y,1u),quadBroadcast(value.z,1u),quadBroadcast(value.w,1u)),f.x),
               mix(vec4<f32>(quadBroadcast(value.x,2u),quadBroadcast(value.y,2u),quadBroadcast(value.z,2u),quadBroadcast(value.w,2u)),vec4<f32>(quadBroadcast(value.x,3u),quadBroadcast(value.y,3u),quadBroadcast(value.z,3u),quadBroadcast(value.w,3u)),f.x),f.y);
}
#endif

// Return the start word, columns, width and height of one resident mip.
fn neural_level(model:texture_2d<f32>, base_word:u32, flags:u32, level:u32) -> vec4<u32> {
    var size=vec2<u32>(packed_word(model,base_word+1u),packed_word(model,base_word+2u));
    var base=base_word+133u;
    for(var j=0u;j<level;j++){
        base+=neural_stride(size,flags);
        size=max(size/2u,vec2<u32>(1u));
    }
    return vec4<u32>(base,(size.x+3u)/4u,size);
}

fn neural_texel(model:texture_2d<f32>, base_word:u32, flags:u32, offset:u32, columns:u32, p:vec2<u32>) -> vec4<f32> {
    var at=offset+4u*(p.y/4u*columns+p.x/4u);
    var q=p;
    if (flags&65536u)!=0u {
        let table=offset+(p.y/32u)*((columns+7u)/8u)+p.x/32u;
        let decoded=neural_page(packed_word(model,table),p);
        at=base_word+decoded.x;
        q=decoded.yz;
    }
    var decoder=base_word+5u;
    if (flags&2097152u)!=0u {
        // Small maps share the weights preceding the entire bundle.
        decoder-=packed_word(model,base_word+3u);
        at-=128u;
    }
    var block=neural_block(base_word,at,flags);
    if (flags&1048576u)!=0u {
        let entry=packed_word(model,base_word+133u+(at-base_word-133u)/4u);
        block=neural_variable(base_word,entry,q);
    }
    let pixel=decoder+(q.y%4u)*4u+q.x%4u;
    let center=bytes4(packed_word(model,block.x));
    if block.y==0u{return neural_color(center,flags);}
    let scale=bytes4(packed_word(model,block.x+1u));
    var sum=vec4<i32>(0);
    for(var k=0u;k<2u;k++){
        let z=signed4(packed_word(model,block.y+k));
        let row=pixel+64u*k;
        sum+=signed4(packed_word(model,row))*z.x+signed4(packed_word(model,row+16u))*z.y
            +signed4(packed_word(model,row+32u))*z.z+signed4(packed_word(model,row+48u))*z.w;
    }
    return neural_finish(center,scale,sum,flags);
}

// Repeat each tap separately, including the neighbours across the seam.
// Filtering is in linear light, after per-texel reconstruction.
fn neural_bilinear(model:texture_2d<f32>, base_word:u32, flags:u32, uv: vec2<f32>, info: vec4<u32>) -> vec4<f32> {
    let size = info.zw;
    let pos = fract(uv) * vec2<f32>(size) - vec2<f32>(0.5);
    let f = fract(pos);
    let a = vec2<u32>(vec2<i32>(floor(pos)) + vec2<i32>(size)) % size;
    let b = (a + 1u) % size;
    var taps: array<vec4<f32>, 4>;
    for (var i = 0u; i < 4u; i++) {
        let p = select(a, b, vec2<bool>((i & 1u) != 0u, i >= 2u));
        taps[i] = neural_texel(model, base_word, flags, info.x, info.y, p);
    }
    return mix(mix(taps[0], taps[1], f.x), mix(taps[2], taps[3], f.x), f.y);
}

fn neural_grad(model:texture_2d<f32>, base_word:u32, uv: vec2<f32>, ux:vec2<f32>, uy:vec2<f32>) -> vec4<f32> {
    // Take derivatives before wrapping to avoid blurring repeat boundaries.
    let size = vec2<f32>(f32(packed_word(model,base_word+1u)), f32(packed_word(model,base_word+2u)));
    let dx = ux * size;
    let dy = uy * size;
    let flags=packed_word(model,base_word+4u);
    let last = (flags & 255u) - 1u;
    var footprint = max(1.0, max(dot(dx,dx),dot(dy,dy)));
    var taps = 1u;
    var axis = vec2<f32>(0.0);
    let limit = 1u + ((material.uv_sets.w >> 10u) & 15u);
    if limit > 1u {
        // Eigenvalues of J J^T in texel space. The determinant gives the
        // minor radius without subtracting nearly equal eigenvalues.
        let a = dx.x*dx.x + dy.x*dy.x;
        let b = dx.x*dx.y + dy.x*dy.y;
        let d = dx.y*dx.y + dy.y*dy.y;
        let lambda = 0.5*(a+d+length(vec2<f32>(a-d,2.0*b)));
        if lambda > 1.0 {
            let area = dx.x*dy.y - dx.y*dy.x;
            footprint = max(1.0,max(area*area/lambda,lambda/f32(limit*limit)));
            taps = min(limit,max(1u,u32(ceil(sqrt(lambda/footprint)-0.0001))));
            if taps>1u {
                let v = select(vec2<f32>(b,lambda-a),vec2<f32>(lambda-d,b),a>=d);
                axis = normalize(v)*sqrt(lambda)/size;
            }
        }
    }
    let level = min(0.5 * log2(footprint), f32(last));
    #ifdef NEURAL_QUAD
    if (flags & 0x00ff0000u)==0u && limit==1u {
        let quad_color=neural_quad(model,base_word,flags,uv,vec2<u32>(size),level==0.0);
        if quad_color.a>=0.0 {return quad_color;}
    }
#endif
    let info = neural_level(model,base_word,flags, u32(level));
    let next_size = max(info.zw / 2u, vec2<u32>(1u));
    let next_base = info.x + neural_stride(info.zw,flags);
    let next = vec4<u32>(next_base, (next_size.x + 3u) / 4u, next_size);
    var sum = vec4<f32>(0.0);
    for(var i=0u;i<taps;i++){
        let st = uv+axis*((f32(i)+0.5)/f32(taps)-0.5);
        var c = neural_bilinear(model,base_word,flags,st,info);
        if fract(level)>0.0 {
            c = mix(c,neural_bilinear(model,base_word,flags,st,next),fract(level));
        }
        sum+=c;
    }
    return sum/f32(taps);
}

fn neural_channel(model:texture_2d<f32>, base_word:u32,uv:vec2<f32>)->vec4<f32>{
    return neural_grad(model,base_word,uv,dpdx(uv),dpdy(uv));
}
