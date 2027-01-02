// Camera-side Stokes weights. Intensity stays in beta. Keep Q,U,V
// normalized in the transverse frame (axis, cross(ray,axis)).
var<private> analyzer:vec3<f32>;
var<private> stokes:vec3<f32>;

fn transverse(d:vec3<f32>,axis:vec3<f32>)->vec3<f32>{
    var x=axis-d*dot(axis,d);
    if dot(x,x)<1e-10 {
        x=cross(d,select(vec3<f32>(0.0,1.0,0.0),vec3<f32>(1.0,0.0,0.0),abs(d.y)>0.9));
    }
    return normalize(x);
}

fn polar_begin(d:vec3<f32>)->f32{
    let angle=bitcast<f32>(rt_out[18]);
    let right=vec3<f32>(frame.view[0].x,frame.view[1].x,frame.view[2].x);
    let up=vec3<f32>(frame.view[0].y,frame.view[1].y,frame.view[2].y);
    analyzer=transverse(d,right*cos(angle)+up*sin(angle));
    let enabled=(rt_out[16]&64u)!=0u;
    stokes=vec3<f32>(select(0.0,1.0,enabled),0.0,0.0);
    return select(1.0,0.5,enabled);
}

// Rotate twice the incidence-plane angle, then apply the Mueller
// matrix of the two Fresnel amplitudes. For TIR their relative phase
// can turn linearly polarized light into elliptical polarization.
fn polar_interface(d:vec3<f32>,outgoing:vec3<f32>,facet:GlassFacet,
    eta:f32,sheet:bool,reflected:bool)->f32{
    let c=clamp(-dot(facet.normal,d),0.0,1.0);
    let t=facet.fresnel.y;
    var s=cross(d,facet.normal);
    if dot(s,s)<1e-10 {s=analyzer;}
    s=normalize(s);
    let x=dot(analyzer,s);
    let y=dot(cross(d,analyzer),s);
    let a=x*x-y*y;
    let b=2.0*x*y;
    let q=a*stokes.x+b*stokes.y;
    let u=a*stokes.y-b*stokes.x;
    let v=stokes.z;
    analyzer=transverse(outgoing,s);
    if t<=0.0 {
        let evanescent=sqrt(max(0.0,eta*eta*(1.0-c*c)-1.0));
        let phase=2.0*(atan2(eta*evanescent,c)-atan2(evanescent,eta*c));
        stokes=vec3<f32>(q,u*cos(phase)-v*sin(phase),v*cos(phase)+u*sin(phase));
        return 1.0;
    }
    let rs=(eta*c-t)/(eta*c+t);
    let rp=(c-eta*t)/(c+eta*t);
    var power=vec2<f32>(rs*rs,rp*rp);
    if sheet && facet.alpha==0.0 {power=2.0*power/(1.0+power);}
    if !reflected {power=1.0-power;}
    let sum=0.5*(power.x+power.y);
    let diff=0.5*(power.x-power.y);
    let gain=max(0.0,sum+q*diff);
    let cross_gain=sqrt(max(0.0,power.x*power.y))*select(1.0,sign(rs*rp),reflected);
    stokes=vec3<f32>(diff+q*sum,u*cross_gain,v*cross_gain)/max(1e-10,gain);
    stokes/=max(1.0,length(stokes));
    let pdf=select(1.0-facet.fresnel.x,facet.fresnel.x,reflected);
    if pdf<=0.0 {
        // Only a film reflects here. Coatings keep their scalar response.
        stokes=vec3<f32>(0.0);
        return 1.0;
    }
    return gain/max(1e-10,pdf);
}
