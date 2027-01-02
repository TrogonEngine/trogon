// Package meshopt is the bake step for mesh LOD chains and meshlets
// (decision 0018): the geometry that per-view LOD selection and GPU
// meshlet culling read. It is pure Go with no dependencies beyond the
// standard library, and it runs in the bake library only.
//
// # Meshes
//
// Every function takes the same mesh: pos holds stride float32s per
// vertex, with x, y and z first, and indices is a triangle list. Other
// attributes in the stride are carried along untouched: no function
// creates or moves a vertex, so every LOD and every meshlet indexes the
// one vertex buffer of the source mesh.
//
// # Simplification
//
// [Simplify] collapses edges in order of quadric error (Garland and
// Heckbert), keeping one endpoint of each collapsed edge. The error is
// the mean squared distance to the area-weighted planes of the triangles
// merged into a vertex; its square root is reported as an object-space
// distance. Collapses that flip a triangle, make one of zero area or make
// the surface non-manifold are refused.
//
// Vertices that share an exact position are joined for topology, so a UV
// or normal seam is not an open border. Seam vertices are never removed,
// though their neighbors may collapse onto them; a mesh made of unshared
// faces (flat shading) therefore does not simplify. Open borders are held
// by extra planes and move only along themselves. [SeamLocks] locks both
// borders and seams; [LODChain] uses it, so its levels keep the mesh's
// outline and never crack along a seam.
//
// [LODChain] builds the chain: level 0 is the input and each further
// level has about half the triangles of the one before, simplified from
// the full mesh, with non-decreasing errors.
//
// # Meshlets
//
// [BuildMeshlets] cuts a triangle list into clusters of at most maxVerts
// distinct vertices and maxTris triangles, grown greedily by shared
// vertices and nearness, and reorders the indices so each cluster is one
// contiguous range. Each [Meshlet] carries a bounding sphere and a normal
// cone in meshoptimizer's convention; its doc gives the culling tests.
//
// # Determinism
//
// The same input gives the same output bytes on every machine (rule W9):
// no result depends on map order, ties are broken by index, there are no
// goroutines, and every floating-point product is rounded explicitly so
// no CPU fuses it into an FMA.
package meshopt
