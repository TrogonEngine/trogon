// Rear reference plane at z=0, with positive z towards the scene.
struct LensRay {
    point: vec3<f32>,
    direction: vec3<f32>,
    gain: f32,
    mask: f32,
};

fn lens_number(slot:u32)->f32 {return bitcast<f32>(rt_out[slot]);}

// Twelve by eight field regions, each with sixteen equal-area
// rings and sixteen angle strata. The third component is 1 / PDF.
fn lens_sample(table:u32, uv:vec2<f32>, sample_uv:vec2<f32>)->vec3<f32> {
    let offset=rt_out[table+5u];
    if offset==0u {return vec3<f32>(sample_uv,1.0);}
    let tile=min(vec2<u32>(11u,7u),vec2<u32>(uv*vec2<f32>(12.0,8.0)));
    let start=table+offset+(tile.y*12u+tile.x)*256u;
    var lo=0u;
    var hi=255u;
    for (var i=0u; i<8u; i++) {
        let mid=(lo+hi)/2u;
        if sample_uv.x<lens_number(start+mid) {hi=mid;} else {lo=mid+1u;}
    }
    var begin=0.0;
    if lo!=0u {begin=lens_number(start+lo-1u);}
    let width=lens_number(start+lo)-begin;
    let local=vec2<f32>((sample_uv.x-begin)/width,sample_uv.y);
    return vec3<f32>((vec2<f32>(f32(lo%16u),f32(lo/16u))+local)/16.0,1.0/(256.0*width));
}

// Solve the conic plus the r^4, r^6 and r^8 correction by intersecting
// successive tangent planes. Outside the disk, restart at the rim height.
fn asphere_hit(k:u32,vertex:f32,radius:f32,limit:f32,p:vec3<f32>,d:vec3<f32>)->vec4<f32>{
    let conic=lens_number(k+5u);
    let a=lens_number(k+6u);
    let b=lens_number(k+7u);
    let e=lens_number(k+8u);
    var c=0.0;
    if radius!=0.0 {c=1.0/radius;}
    var t=(vertex-p.z)/d.z;
    for (var it=0u;it<10u;it++){
        let h=p+t*d;
        let r2=dot(h.xy,h.xy);
        let q=min(r2,limit);
        let root=sqrt(max(0.0000001,1.0-(1.0+conic)*q*c*c));
        let sag=q*(c/(1.0+root)+q*(a+q*(b+q*e)));
        let slope=c/root+q*(4.0*a+q*(6.0*b+q*8.0*e));
        let n=vec3<f32>(h.xy*slope,-1.0);
        let error=h.z-vertex-sag;
        if abs(error)<0.00001+0.0000002*abs(vertex) {return vec4<f32>(normalize(n),t);}
        if r2>limit {t=(vertex+sag-p.z)/d.z;} else {t+=error/dot(n,d);}
    }
    return vec4<f32>(0.0);
}

fn lens_stop(xy:vec2<f32>,radius:f32,field:vec2<f32>)->bool {
    var v=xy*vec2<f32>(1.0,-1.0)/radius;
    var edge=1.0;
    if frame.iris.w>0.0 {
        let axis=field/max(length(field),0.0001);
        let loss=frame.focus.w*min(0.9,0.5*dot(field,field));
        v+=axis*dot(v,axis)*loss/(1.0-loss);
        v.x/=frame.iris.w;
        if frame.iris.x>=3.0 && dot(v,v)>0.0 {
            let sector=6.2831853/frame.iris.x;
            let a=(atan2(v.y,v.x)-frame.iris.y)/sector;
            edge=mix(cos(0.5*sector)/cos((a-round(a))*sector),1.0,frame.iris.z);
        }
    }
    return dot(v,v)<=edge*edge;
}

// Coherent single-layer interference, incoherent between elements.
// The two admittances are s and p. A lossless interface has T=1-R.
fn lens_reflection(k:u32,n1:f32,n2:f32,ci:f32,ct:f32,nm:f32,bare:f32)->f32{
    let film=lens_number(k+9u);
    if film==0.0 || ct<=0.0 {return bare;}
    let sin2=n1*n1*max(0.0,1.0-ci*ci)/(film*film);
    if sin2>=1.0 {return 1.0;}
    let cf=sqrt(1.0-sin2);
    let y1=n1*vec2<f32>(ci,1.0/ci);
    let y2=n2*vec2<f32>(ct,1.0/ct);
    let yf=film*vec2<f32>(cf,1.0/cf);
    let r=(y1-yf)/(y1+yf);
    let s=(yf-y2)/(yf+y2);
    let phase=12.5663706*film*lens_number(k+10u)*cf/select(550.0,nm,nm>0.0);
    let inter=2.0*r*s*cos(phase);
    let power=(r*r+s*s+inter)/(1.0+r*r*s*s+inter);
    return clamp(0.5*(power.x+power.y),0.0,1.0);
}

// Shift the film sample before tracing. Frequencies span +/-32 cycles
// per pupil diameter. A wider iris produces a narrower Fourier pattern.
fn lens_diffraction(table:u32, nm:f32, pixel:vec2<u32>,seed:u32)->vec2<f32>{
    let offset=rt_out[table+11u];
    if offset==0u {return vec2<f32>(0.0);}
    let uv=hash2(pixel,seed+83451u);
    let proposal=min(65535u,u32(uv.x*65536.0));
    let k=table+offset+2u*proposal;
    let cell=select(rt_out[k+1u],proposal,uv.y<lens_number(k));
    let freq=(vec2<f32>(f32(cell&255u),f32(cell>>8u))-128.5+hash2(pixel,seed+95131u))*0.25;
    let squeeze=select(1.0,frame.iris.w,frame.iris.w>0.0);
    let wavelength=select(550.0,nm,nm>0.0)*0.000001;
    return vec2<f32>(freq.x/squeeze,freq.y)*wavelength*(-lens_number(table+2u))/(2.0*lens_number(table+3u));
}

fn lens_ray(table:u32, pinhole:vec3<f32>, aperture:vec2<f32>, nm:f32,field:vec2<f32>,choice:f32,blur:vec2<f32>)->LensRay {
    let blocked=LensRay(vec3<f32>(0.0),vec3<f32>(0.0,0.0,1.0),0.0,0.0);
    let gap=lens_number(table+1u);
    let film_point=pinhole.xy/(-pinhole.z)*lens_number(table+2u)+blur;
    let stop=lens_number(table+6u);
    var r=lens_number(table+3u);
    var mask=1.0;
    if stop>0.0 {
        let bound=max(length(film_point),lens_number(table+14u));
        mask=bound*bound/(r*r);
        r=bound;
    }
    var point=vec3<f32>(aperture*r,0.0);
    var dir=normalize(vec3<f32>(point.xy-film_point,gap));
    var gain=dir.z*dir.z*dir.z*dir.z*mask;
    var index=1.0;
    let count=rt_out[table];
    let ghosts=rt_out[table+8u];
    var pair=0u;
    if ghosts>0u {
        let isolate=rt_out[table+9u]!=0u;
        let prob=select(0.125,1.0,isolate);
        if choice<prob {
            let i=min(ghosts-1u,u32(choice*f32(ghosts)/prob));
            pair=rt_out[table+12u*(count+1u)+i];
            gain*=f32(ghosts)/prob;
            if !isolate {mask=0.0;}
        } else {
            gain/=1.0-prob;
            mask/=1.0-prob;
        }
    }
    var j=0u;
    var reverse=false;
    // A selected ghost retraces the interval between two surfaces,
    // then traverses that interval once more in the forward direction.
    for(var visit=0u;visit<3u*count;visit++){
        if j>=count {break;}
        let k=table+12u*(j+1u);
        let vertex=lens_number(k);
        let radius=lens_number(k+1u);
        let clear_radius=lens_number(k+2u);
        let media=select(k,k-12u,reverse);
        var next=1.0;
        if !reverse || j!=0u {
            next=lens_number(media+3u);
            if nm>0.0 {next=max(1.0,next+lens_number(media+4u)*(523655.0/(nm*nm)-1.5168));}
        }
        let side=select(1.0,-1.0,reverse);
        var normal=vec3<f32>(0.0,0.0,-1.0);
        var travel=(vertex-point.z)/dir.z;
        if (rt_out[k+5u]|rt_out[k+6u]|rt_out[k+7u]|rt_out[k+8u])!=0u {
            let hit=asphere_hit(k,vertex,radius,clear_radius*clear_radius,point,dir);
            normal=hit.xyz;
            travel=hit.w;
        } else if radius!=0.0 {
            let centre=vec3<f32>(0.0,0.0,vertex+radius);
            let delta=centre-point;
            let proj=dot(delta,dir);
            let det=radius*radius-dot(delta,delta)+proj*proj;
            if det<=0.0 {return blocked;}
            travel=proj-side*sign(radius)*sqrt(det);
            normal=normalize((point+travel*dir-centre)*sign(radius));
        }
        if !(travel>0.0) {return blocked;}
        if stop>0.0 {
            let t=(stop-point.z)/dir.z;
            if t>0.0 && t<travel && !lens_stop(point.xy+t*dir.xy,lens_number(table+7u),field) {return blocked;}
        }
        point+=travel*dir;
        if dot(point.xy,point.xy)>clear_radius*clear_radius {return blocked;}
        normal*=side;
        let cosine=-dot(dir,normal);
        if cosine<=0.0 {return blocked;}
        let eta=index/next;
        let fresnel=ref_fresnel(cosine,eta,false);
        let power=lens_reflection(k,index,next,cosine,fresnel.y,nm,fresnel.x);
        if pair!=0u && j==select(pair>>8u,pair&255u,reverse) {
            gain*=power;
            dir=normalize(dir+2.0*cosine*normal);
            if reverse {pair=0u;}
            reverse=!reverse;
        } else {
            if fresnel.y<=0.0 {return blocked;}
            gain*=1.0-power;
            dir=normalize(eta*dir+(eta*cosine-fresnel.y)*normal);
            index=next;
        }
        if select(dir.z<=0.0,dir.z>=0.0,reverse) {return blocked;}
        j=select(j+1u,j-1u,reverse);
    }
    if reverse || j!=count {return blocked;}
    return LensRay(vec3<f32>(point.xy,lens_number(table+4u)-point.z)*0.001,vec3<f32>(dir.xy,-dir.z),gain,mask);
}
