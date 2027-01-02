// Reference generator only. Build against OpenSubdiv 3.7 (see kettle.py).
// Enumerate children starting at their parent corner so the exported
// positions follow first-use order, independent of Far's numbering.
#include <opensubdiv/far/topologyDescriptor.h>
#include <opensubdiv/far/primvarRefiner.h>
#include <algorithm>
#include <array>
#include <iomanip>
#include <iostream>
#include <memory>
#include <vector>

namespace Far = OpenSubdiv::Far;
namespace Sdc = OpenSubdiv::Sdc;
struct Point {
    std::array<double,3> xyz;
    void Clear() { xyz.fill(0); }
    void AddWithWeight(Point const& p,double w) {
        for(int i=0;i<3;++i) xyz[i]+=w*p.xyz[i];
    }
};
using Face=std::pair<int,std::vector<int>>;
int main() {
    std::cout << std::setprecision(12);
    int levels,scheme,boundary,smooth,n,f,creases,corners;
    while(std::cin >> levels >> scheme >> boundary >> smooth >> n >> f >> creases >> corners) {
        Far::TopologyDescriptor desc;
        std::vector<Point> data(n);
        for(auto& p:data) for(auto& x:p.xyz) std::cin>>x;
        std::vector<int> counts(f),indices,pairs(2*creases),ids(corners);
        std::vector<float> ew(creases),vw(corners);
        std::vector<Face> faces;
        for(int i=0;i<f;++i) {
            std::cin>>counts[i];
            std::vector<int> face(counts[i]);
            for(int& v:face) std::cin>>v;
            faces.push_back({i,face});
            indices.insert(indices.end(),face.begin(),face.end());
        }
        for(int i=0;i<creases;++i) std::cin>>pairs[2*i]>>pairs[2*i+1]>>ew[i];
        for(int i=0;i<corners;++i) std::cin>>ids[i]>>vw[i];
        if(!std::cin) return 1;
        desc.numVertices=n;
        desc.numFaces=f;
        desc.numVertsPerFace=counts.data();
        desc.vertIndicesPerFace=indices.data();
        desc.numCreases=creases;
        desc.creaseVertexIndexPairs=pairs.data();
        desc.creaseWeights=ew.data();
        desc.numCorners=corners;
        desc.cornerVertexIndices=ids.data();
        desc.cornerWeights=vw.data();
        Sdc::Options opts;
        opts.SetVtxBoundaryInterpolation(Sdc::Options::VtxBoundaryInterpolation(boundary));
        if(smooth) opts.SetTriangleSubdivision(Sdc::Options::TRI_SUB_SMOOTH);
        using Factory=Far::TopologyRefinerFactory<Far::TopologyDescriptor>;
        auto kind=scheme==1?Sdc::SCHEME_LOOP:scheme==2?Sdc::SCHEME_BILINEAR:Sdc::SCHEME_CATMARK;
        std::unique_ptr<Far::TopologyRefiner> ref(Factory::Create(desc,Factory::Options(kind,opts)));
        if(!ref) return 2;
        Far::TopologyRefiner::UniformOptions settings(levels);
        settings.fullTopologyInLastLevel=true;
        ref->RefineUniform(settings);
        Far::PrimvarRefinerReal<double> evaluator(*ref);
        for(int step=0;step<levels;++step) {
            auto const& a=ref->GetLevel(step);
            auto const& b=ref->GetLevel(step+1);
            std::vector<Point> child(b.GetNumVertices());
            evaluator.Interpolate(step+1,data,child);
            data.swap(child);
            std::vector<Face> next;
            for(auto const& [id,face]:faces) {
                auto insert=[&](int start,bool middle) {
                    for(auto j:a.GetFaceChildFaces(id)) {
                        auto values=b.GetFaceVertices(j);
                        auto it=std::find(values.begin(),values.end(),start);
                        if(it==values.end())continue;
                        if(middle && j!=a.GetFaceChildFaces(id)[3])continue;
                        std::vector<int> ids(values.begin(),values.end());
                        std::rotate(ids.begin(),ids.begin()+(it-values.begin()),ids.end());
                        next.push_back({j,ids});
                        return;
                    }
                    std::abort();
                };
                for(int i:face) insert(a.GetVertexChildVertex(i),false);
                if(scheme==1) insert(a.GetEdgeChildVertex(a.FindEdge(face[0],face[1])),true);
            }
            faces.swap(next);
        }
        std::vector<Point> limit(data.size());
        evaluator.Limit(data,limit);
        std::vector<bool> used(data.size());
        for(auto const& [id,face]:faces) {
            if(ref->GetLevel(levels).IsFaceHole(id)) continue;
            for(int v:face) if(!used[v]) {
                used[v]=true;
                auto const& p=limit[v].xyz;
                std::cout<<p[0]<<" "<<p[1]<<" "<<p[2]<<"\n";
            }
        }
        std::cout<<"end\n";
    }
}
