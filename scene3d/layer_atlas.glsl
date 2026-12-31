// WebGL 2 fallback for materials exceeding the fragment texture budget.
// Descriptors and mip offsets are in scene3d/atlas.go. Use integer loads
// so adjacent mip levels cannot bleed into one another.
vec4 atlasLoad(uint index) {
    uint width=uint(textureSize(layer0,0).x);
    return texelFetch(layer0,ivec2(index%width,index/width),0);
}
uint atlasWord(uint index) {
    uvec4 b=uvec4(atlasLoad(index)*255.+.5);
    return b.r|(b.g<<8u)|(b.b<<16u)|(b.a<<24u);
}
float atlasUV(float x,uint mode) {
    if(mode==1u) return clamp(x,0.,1.);
    if(mode==2u) return 1.-abs(2.*fract(.5*x)-1.);
    return fract(x);
}
vec4 atlasColor(uint index,uint mode) {
    vec4 c=atlasLoad(index);
    if((mode&256u)!=0u) c.rgb=mix(pow((c.rgb+.055)/1.055,vec3(2.4)),c.rgb/12.92,lessThanEqual(c.rgb,vec3(.04045)));
    return c;
}
vec4 atlasLevel(uint desc,uvec2 size,uint level,uint mode,vec2 st,bool nearest) {
    uint offset=atlasWord(desc+2u+level);
    uvec2 dim=max(uvec2(1u),size>>level);
    vec2 xy=st*vec2(dim);
    if(nearest){
        uvec2 p=min(uvec2(xy),dim-1u);
        return atlasColor(offset+p.x+dim.x*p.y,mode);
    }
    vec2 first=floor(xy-.5),w=fract(xy-.5);
    uvec2 last=dim-1u, lo=uvec2(max(first,vec2(0.))),hi=min(uvec2(first+1.),last);
    if((mode&3u)==0u) {
        if(first.x<0.) lo.x=last.x;
        if(first.x>=float(last.x)) hi.x=0u;
    }
    if((mode&12u)==0u) {
        if(first.y<0.) lo.y=last.y;
        if(first.y>=float(last.y)) hi.y=0u;
    }
    uint top=offset+lo.y*dim.x, bottom=offset+hi.y*dim.x;
    return mix(mix(atlasColor(top+lo.x,mode),atlasColor(top+hi.x,mode),w.x),
               mix(atlasColor(bottom+lo.x,mode),atlasColor(bottom+hi.x,mode),w.x),w.y);
}
vec4 atlasSampleAt(int slot,vec2 coord,vec2 gx,vec2 gy,bool explicitLod,float requested) {
    uint desc=uint(slot)*22u, wh=atlasWord(desc), mode=atlasWord(desc+1u);
    uvec2 size=uvec2(wh&65535u,wh>>16u);
    if((mode&512u)!=0u){
        vec3 u=uintBitsToFloat(uvec3(atlasWord(desc+16u),atlasWord(desc+17u),atlasWord(desc+18u)));
        vec3 v=uintBitsToFloat(uvec3(atlasWord(desc+19u),atlasWord(desc+20u),atlasWord(desc+21u)));
        coord=vec2(dot(u.xy,coord)+u.z,dot(v.xy,coord)+v.z);
        gx=vec2(dot(u.xy,gx),dot(v.xy,gx));
        gy=vec2(dot(u.xy,gy),dot(v.xy,gy));
    }
    vec2 st=vec2(atlasUV(coord.x,mode&3u),atlasUV(coord.y,(mode>>2u)&3u));
    vec2 dx=gx*vec2(size),dy=gy*vec2(size);
    float rho=max(dot(dx,dx),dot(dy,dy));
    bool nearest=(mode & ((explicitLod?requested>0.:rho>1.)?32u:16u))!=0u;
    float last=floor(log2(float(max(size.x,size.y))));
    float inferred=(mode&128u)!=0u?0.:.5*log2(max(1.,rho));
    float lod=clamp(explicitLod?requested:inferred,0.,last);
    uint level=uint(lod+((mode&64u)!=0u?.5:0.));
    vec4 low=atlasLevel(desc,size,level,mode,st,nearest);
    if(float(level)>=last||(mode&64u)!=0u||fract(lod)==0.)return low;
    return mix(low,atlasLevel(desc,size,level+1u,mode,st,nearest),fract(lod));
}

vec4 atlasSample(int slot,vec2 coord) {
    return atlasSampleAt(slot,coord,dFdx(coord),dFdy(coord),false,0.);
}
vec4 graph_sample(int slot,vec2 coord) {
    return atlasSample(slot,coord);
}
vec4 graph_sample_grad(int slot,vec2 coord,vec2 dx,vec2 dy) {
    return atlasSampleAt(slot,coord,dx,dy,false,0.);
}
vec4 graph_sample_lod(int slot,vec2 coord,float level) {
    return atlasSampleAt(slot,coord,vec2(0.),vec2(0.),true,level);
}
uvec3 graphDimensions(int slot,float lod) {
    uint wh=atlasWord(uint(slot)*22u);
    uvec2 size=uvec2(wh&65535u,wh>>16u);
    uint level=uint(clamp(lod,0.,floor(log2(float(max(size.x,size.y))))));
    return uvec3(max(uvec2(1u),size>>level),level);
}
vec2 graph_texture_size(int slot,float level) {
    return vec2(graphDimensions(slot,level).xy);
}
vec4 graph_texel_fetch(int slot,vec2 xy,float lod) {
    uvec3 info=graphDimensions(slot,lod);
    if(!all(greaterThanEqual(xy,vec2(0.)))||!all(lessThan(xy,vec2(info.xy))))return vec4(0.);
    uint desc=uint(slot)*22u;
    return atlasColor(atlasWord(desc+2u+info.z)+uint(xy.y)*info.x+uint(xy.x),atlasWord(desc+1u));
}
