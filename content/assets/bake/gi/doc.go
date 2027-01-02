// Package gi is the ray-traced global-illumination bake (decision 0017):
// a CPU path tracer over a bounding volume hierarchy that bakes an
// irradiance volume, a 3D grid of probes that each hold L1 spherical
// harmonics of the light arriving there. The renderer samples the volume
// for indirect diffuse light.
//
// # Conventions
//
// Units are metres. Colours are linear RGB. Y is up and the coordinate
// system is right-handed. A triangle's front face is the one its vertices
// wind counter-clockwise around, as in glTF; its normal is
// (b-a)×(c-a).
//
// Light follows the renderer (plugins/render/shaders/pbr.wgsl). A light's
// colour is what a white diffuse surface facing it reflects: a diffuse
// surface of albedo a, lit by a light of colour C at incidence cosθ,
// sends out radiance a·C·cosθ. There is no 1/π in the diffuse term.
// Point lights fade with the renderer's windowed inverse square. The sky
// is the renderer's gradient (env.wgsl). An emissive triangle sends out
// its emissive colour as radiance.
//
// # What the volume holds
//
// The renderer lights each surface with the sun and the point lights
// itself, with shadow maps. The volume holds the rest: the sky (now
// occluded by the scene), emissive surfaces, and every bounce of light
// off the scene, from all sources. It does not hold the sun or the point
// lights as seen straight from a probe.
//
// [Volume.SH] stores, per probe, L1 SH coefficients of E(n)/π, where
// E(n) is the irradiance onto a surface with normal n. That is the value
// the shader multiplies by the diffuse albedo, as it does with the IBL
// irradiance cube: under a uniform sky of radiance L, [Volume.Eval]
// returns L for every normal. See [Volume] for the exact formula.
//
// # Probe validity
//
// A probe inside a wall sees back faces. The bake counts the fraction of
// a probe's rays whose first hit is a back face; [Volume.Valid] is one
// minus that fraction. Back faces are black. A probe with Valid below
// 0.5 has its coefficients replaced by the validity-weighted mean of its
// valid neighbours, so plain trilinear filtering, as a GPU 3D texture
// does, does not pull wall-interior darkness into rooms.
//
// # Determinism
//
// Every probe has its own random stream, seeded from [Options.Seed] and
// the probe's index, so the result does not depend on the number of
// workers. [BuildBVH] is deterministic too.
package gi
