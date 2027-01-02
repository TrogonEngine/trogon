#version 300 es
precision highp float;
uniform highp sampler2D sceneColor, sceneDepth;
uniform highp sampler2D sunDepth;
uniform mat4 shadowVP;
uniform bool shadowed;
uniform vec4 fogShape;
uniform highp samplerCube sky;
uniform mat4 inverseVP,previousVP,vp;
uniform vec3 eye,sunDirection,sunColor;
uniform vec4 settings,lens,fog,shafts;
uniform bool background, passthrough;
in vec2 uv;
out vec4 color;
vec3 worldAt(vec2 point,float d){
    vec4 p=inverseVP*vec4(point*2.-1.,d*2.-1.,1.);
    return p.xyz/p.w;
}
vec3 imageAt(vec2 point){return texture(sceneColor,clamp(point,0.,1.)).rgb;}
float depthAt(vec2 point){return texture(sceneDepth,clamp(point,0.,1.)).r;}
// filters
void main(){
    vec2 pixel=1./vec2(textureSize(sceneColor,0));
    float depth=depthAt(uv);
    vec3 rgb=imageAt(uv);
    vec3 pos=worldAt(uv,depth);
    vec3 ray=normalize(pos-eye);
    float dist=length(pos-eye);
    vec3 n=normalize(cross(dFdx(pos),dFdy(pos)));
    if (depth>=1. && background) {
        vec3 hdr=textureLod(sky,ray,0.).rgb;
        rgb=pow(hdr/(1.+hdr),vec3(1./2.2));
    }
    if (depth<1.) {
        if(lens.x>0.||lens.z>0.){
            vec4 prev=previousVP*vec4(pos,1.);
            vec2 motion=clamp((uv-prev.xy/prev.w*.5-.5)*lens.x,-24.*pixel,24.*pixel);
            float radius=lens.y>0. ? min(12.,lens.z*abs(1.-lens.y/max(dist,.001))) : 0.;
            vec3 sum=rgb;
            for (int i=0;i<8;i++){
                float t=float(i);
                vec2 disc=vec2(cos(2.4*t),sin(2.4*t))*sqrt((t+.5)/8.);
                sum+=imageAt(uv+disc*radius*pixel+motion*(t/7.-.5));
            }
            rgb=sum/9.;
        }
        if(settings.y>0.){
            float occ=0.;
            for(int i=0;i<12;i++){
                float a=float(i)*2.4;
                vec2 pt=uv+vec2(cos(a),sin(a))*pixel*(2.+float(i)*1.3);
                vec3 delta=worldAt(pt,depthAt(pt))-pos;
                occ+=max(0.,dot(n,normalize(delta))-.08)*(1.-smoothstep(0.,.15*dist,length(delta)));
            }
            rgb*=max(.1,1.-occ*settings.y/12.);
        }
        if(settings.z>0.){
            vec3 r=reflect(ray,n);
            for(int i=1;i<=24;i++){
                vec3 q=pos+r*dist*(.018*float(i));
                vec4 p=vp*vec4(q,1.);
                vec2 pt=p.xy/p.w*.5+.5;
                if(p.w<=0.||any(lessThan(pt,vec2(0.)))||any(greaterThan(pt,vec2(1.))))break;
                vec3 hit=worldAt(pt,depthAt(pt));
                float diff=length(q-eye)-length(hit-eye);
                if(diff>=0.&&diff<.025*dist){
                    rgb=mix(rgb,imageAt(pt),settings.z*(1.-abs(dot(n,ray))));
                    break;
                }
            }
        }
    }
    if (fog.w>0.) {
        float endDistance=min(dist,fogShape.z);
        float ds=max(0.,endDistance-shafts.w)/fogShape.w;
        float transmittance=1.;
        vec3 scattered=vec3(0.);
        float forward=.17+.83*pow(max(dot(ray,sunDirection),0.),12.);
        for(int i=0;i<int(fogShape.w);i++){
            vec3 samplePos=eye+ray*(shafts.w+(float(i)+.5)*ds);
            float sigma=fog.w*exp(clamp((fogShape.x-samplePos.y)*fogShape.y,-20.,20.));
            vec3 p=(shadowVP*vec4(samplePos,1.)).xyz*.5+.5;
            float lit=1.;
            if(shadowed && all(greaterThanEqual(p,vec3(0.))) && all(lessThanEqual(p,vec3(1.)))) {
                lit=step(p.z-.0003,texture(sunDepth,p.xy).r);
            }
            float t=exp(-sigma*ds);
            scattered+=transmittance*(1.-t)*(fog.rgb+shafts.rgb*sunColor*forward*lit);
            transmittance*=t;
        }
        rgb=rgb*transmittance+scattered;
    }
    if(settings.x>0.){
        vec3 glow=vec3(0.);
        for(int i=0;i<16;i++){
            float a=float(i)*2.4;
            vec3 c=imageAt(uv+pixel*vec2(cos(a),sin(a))*(2.+float(i)));
            glow+=c*smoothstep(.76,1.,max(c.r,max(c.g,c.b)));
        }
        rgb+=glow*settings.x/16.;
    }
    rgb*=1.-lens.w*smoothstep(.1,.7,distance(uv,vec2(.5)));
    // apply
    float alpha=passthrough ? texture(sceneColor,uv).a : 1.;
    color=vec4(clamp(rgb,0.,alpha),alpha);
}
