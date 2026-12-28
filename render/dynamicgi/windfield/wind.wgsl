// Sample the same field in all raster passes. The offset frequencies
// repeat over 1024 metres, including across floating-origin shifts.
fn wind_position(world: vec4<f32>, height: f32, tip: f32, bend: vec4<f32>) -> vec4<f32> {
    if (bend.w <= 0.0 || frame.wind_phase.w == 0.0) { return world; }
    var velocity = frame.wind.xy;
    for (var i=0u; i<u32(frame.wind.w); i=i+1u) {
        let path = frame.wind_paths[i];
        let flow = frame.wind_flows[i];
        let r = world.xz-path.xy;
        let axis = path.zw-path.xy;
        let gap = r-axis*clamp(dot(r,axis)*flow.z,0.0,1.0);
        velocity += flow.xy*(1.0-smoothstep(0.0,1.0,dot(gap,gap)*flow.w));
    }
    let time = frame.wind_phase.z;
    if frame.wind_phase.w>1.0 && dot(velocity,velocity)>1e-6 {
        let speed=length(velocity);
        let along=velocity/speed;
        let across=vec2<f32>(-along.y,along.x);
        for(var j=0u;j<u32(frame.wind_phase.w)-1u;j++){
            let c=frame.wind_boxes[j*2u];
            let h=frame.wind_boxes[j*2u+1u].xyz;
            let r=world.xz-c.xz;
            let x=dot(r,along)-dot(abs(along),h.xz);
            let y=dot(r,across);
            let reach=max(1.0,12.0*h.y);
            if x<0.0 || x>reach {continue;}
            let width=dot(abs(across),h.xz)+x*0.07;
            let edge=max(0.05,min(0.25*width,0.2*h.y)+0.04*x);
            let side=smoothstep(0.0,2.0*edge,width+edge-abs(y));
            let up=smoothstep(0.0,max(0.01,0.3*h.y),h.y*1.15-abs(world.y-c.y));
            let lee=c.w*side*up*(1.0-smoothstep(0.0,reach,x));
            let swirl=sin(2.2*y+3.1*time-x*0.85)*(0.08+0.18*(1.0-side));
            velocity=velocity*(1.0-0.87*lee)+across*(lee*speed*swirl);
        }
    }
    let p = (world.xz+frame.wind_phase.xy)*(6.2831853/1024.0);
    // Advect the broad front with the prevailing wind. The smaller
    // eddies travel obliquely through it, including inside channels.
    let moving = p-frame.wind.xy*(6.2831853/1024.0)*time;
    let wave = dot(moving,vec2<f32>(34.0,21.0))+time*0.45;
    let gust = sin(wave)+0.57*sin(dot(p,vec2<f32>(39.0,11.0))-time*2.92);
    let h = clamp(height,0.0,1.0);
    let sway = (bend.x+bend.y*h*h)*(0.43+frame.wind.z*gust*0.36);
    let flicker = sin(dot(p,vec2<f32>(124.0,73.0))+world.y*0.61-time*5.7+gust);
    let flutter = bend.z*clamp(tip,0.0,1.0);
    let flow = velocity/max(10.0,length(velocity));
    let shift = flow*(sway+flutter*(0.42+0.45*flicker));
    return world+vec4<f32>(shift.x,flutter*0.45*flicker*length(flow),shift.y,0.0);
}
