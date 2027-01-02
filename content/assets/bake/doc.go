// Package bake is the in-process bake library (§11): the importers that
// turn source files into the baked formats of contracts/assets, the .meta
// sidecars that give sources stable GUIDs, and a content-addressed bake
// cache. cmd/assetbake, the editor and the dev loader all call it
// in-process; a release build does not link it.
//
// # Sources and .meta files
//
// A [Baker] owns an asset root. Every source file the importers claim gets
// a "<file>.meta" sidecar ([Meta]) holding its GUID, importer and
// settings; the baker creates missing ones. Moving a file with its .meta
// keeps its GUID. [Baker.Scan] reports problems instead of guessing:
// duplicate GUIDs (a copied .meta), names that differ only in case or are
// not NFC ([PathProblems]), and orphaned .meta files. [Check] reports the
// same and missing .meta files without writing anything.
// Hidden paths (a name starting with '.') are skipped. The cache lives in
// <root>/.engine/bake by default.
//
// # Importers
//
// [DefaultImporters] are:
//
//	texture   .png .jpg .jpeg  -> Texture: mips averaged in linear light
//	          .psd .psb .kra
//	          .ora .aseprite .ase
//	                              for sRGB, BC7 / BC5 (normal maps) by
//	                              default (decision 0003 option A); ASTC
//	                              4x4 / EAC RG11 on a mobile target
//	ktx2      .ktx2            -> Texture: plain, Zstandard and ZLIB.
//	                              Keep levels the target samples, else
//	                              decode and bake as a .png.
//	wgsl      .wgsl            -> Shader: #include expanded once per
//	                              file, with a line map for errors
//	material  .material        -> Material, from a JSON file
//	                              ([MaterialFile], schema_version 1)
//	materialx .mtlx            -> Materials, Textures: the maths between
//	                              images baked, the rest a surface graph
//	                              ([MaterialXSettings])
//	wav       .wav             -> PCM blob with optional loop_start and loop_end
//	                              in source frames (exclusive end)
//	ogg       .ogg             -> Vorbis stream with the same loop units
//	vdb       .vdb             -> gfx.VolumeClip of smoke, fire or a cloud
//	cube      .cube            -> gfx.ColorTable, a colour look
//	hdr       .hdr             -> Prefiltered Radiance sky blob
//	gltf      .glb .gltf       -> Model, Meshes, Materials, Textures
//	                              (see "glTF import" below)
//
// Add [RawImporter] explicitly to bake other files as blobs. Formats that belong to
// another plugin (the world plugin's .scene and .prefab files) have
// importers written against [assets.Importer], which [Adapt] turns into
// importers of this package; the composition root adds them to
// [Config.Importers]. An importer reads other files through
// [ImportContext.ReadFile], which confines them to the root and records
// them as dependencies, and other sources by GUID through
// [ImportContext.ReadSource] (a scene reads its prefabs), which records
// the source and its .meta; it emits sub-assets with
// [ImportContext.Emit], whose GUIDs derive from the source's
// ([assets.DeriveGUID]). [NewImportContext] runs an importer alone, for
// tests, fuzzing and tools.
//
// # Cache
//
// A bake is keyed by SHA-256 of the importer's name and version, the
// source GUID and path, its canonical settings and its bytes. The
// manifest of a key lists the outputs (GUID, kind, name, object hash) and
// every dependency with its hash; a manifest is used only while all its
// dependencies still hash the same, so editing an #include re-bakes the
// shaders that read it ([Baker.Dependants] lists what a change re-bakes).
// Objects are stored by content hash and written atomically (temp file,
// sync, rename), so a crash never leaves a torn object:
//
//	<cache>/objects/<aa>/<sha256>.g3b
//	<cache>/manifests/<key>.json
//
// The cache is never trusted over the sources. Bakers may share it, in
// one process or several. A manifest that does not parse, names another
// importer or path, or lists outputs whose GUIDs the source does not
// derive is ignored and the source imported again; an object is checked
// against its hash when read, and a damaged or missing one is imported
// again and rewritten.
//
// Importers are deterministic (rule W9): integer-only texture code,
// explicitly rounded geometry math, canonical floats. Baking the same
// sources in two roots, wherever they are, with clean or damaged caches,
// gives byte-identical packs ([Baker.Export]; TestPackIsPathIndependent,
// TestPackRecoversFromDamagedCache).
//
// # Serving and hot reload
//
// [Baker.Open] serves baked bytes by GUID, baking on first use; it is the
// dev build's asset source, so dev and release load the same formats
// through one loader. [Baker.Changed] takes the watcher's changed paths,
// re-bakes what they affect and returns the GUIDs whose bytes changed,
// and every output of a source whose last bake had failed, so that the
// failed reload is retried even when the fix restores the last good bytes.
// [Baker.Export] writes every baked asset as <guid>.g3b for a release
// directory source.
//
// # glTF import
//
// [GLTFImporter] uses github.com/qmuntal/gltf, the glTF library §1 names.
// One .glb or .gltf bakes to several assets.
//
// Sub-asset GUIDs are derived from the source's GUID, the kind and the
// name below, so they survive re-imports and are stable across machines:
//
//	""                   the model (KindModel): the default scene's nodes
//	"mesh/<i>"           glTF mesh i (KindMesh)
//	"material/<i>"       glTF material i (KindMaterial)
//	"material/default"   glTF's default material, when a primitive has none
//	"image/<i>/<use>"    glTF image i baked for a use (KindTexture):
//	                     srgb (base colour, emissive; BC7 sRGB),
//	                     linear (metallic-roughness, occlusion; BC7) or
//	                     normal (normal map; BC5 with Z reconstructed)
//
// Where a mesh, material or image has a "trogon_id" in its extras
// ([IDExtra]), that takes the place of its index: "mesh/id/<id>". The
// Blender add-on of package link writes one for everything it exports, so
// references survive objects being added, removed, renamed and reordered.
//
// An image used both as colour and as data is baked once per use. Images
// whose edges are not multiples of the format's block size are stored
// uncompressed (RGBA8), or as ASTC 4x4 for a larger ASTC block, with a
// warning. Texture compression follows decision 0003 option A
// (recommended, open): BC1/4/5/7 with an uncompressed fallback, and ETC2,
// EAC and ASTC for mobile targets ([MobileTarget]).
//
// # glTF support matrix
//
// The importer supports triangles, the standard attributes,
// metallic-roughness materials, skins, morph targets,
// animations and the default scene's node tree. It converts strips and fans
// to lists. Buffers and images may be embedded or read from the asset root.
//
// Meshes bake [assets.StandardLayout], plus [assets.AttrUV1] for
// TEXCOORD_1 and [assets.AttrColor] for COLOR_0 (RGB or RGBA, float or
// normalised; white on primitives without it) when a primitive has them. A
// texture binding keeps its UV set, 0 or 1, in [assets.TextureRef]. The
// renderer draws UV set 0 only and no vertex colours yet:
// [assets.Mesh.MeshData] leaves them out.
//
// A vertex keeps four skin influences. JOINTS_1, WEIGHTS_1 and further sets
// are read; per vertex the weights of each joint are summed, the four
// largest kept and renormalised to sum to one, and a warning counts the
// vertices that lost a non-zero influence.
//
// Extensions read, which a file may also require:
//
//	KHR_lights_punctual             point, spot and directional lights on
//	                                 model nodes, with or without meshes
//	KHR_mesh_quantization            integer and normalised positions,
//	                                 normals, tangents, UVs and morph
//	                                 target deltas, decoded to floats
//	KHR_texture_transform            baked into the primitive's UVs, as the
//	                                 material format has no UV transform;
//	                                 within a UV set the first bound slot
//	                                 (base colour, metallic-roughness,
//	                                 normal, occlusion, emissive) decides,
//	                                 and slots that differ warn. Its
//	                                 texCoord picks the UV set
//	KHR_materials_emissive_strength  multiplies Emissive
//	KHR_materials_clearcoat          strength and roughness
//	KHR_materials_transmission       partial or full glass transmission
//	KHR_materials_ior                dielectric index of refraction
//	KHR_materials_dispersion         Abbe number for spectral glass volumes
//	KHR_materials_iridescence        thin film strength, IOR and thickness, with maps
//	KHR_materials_specular           dielectric reflectance scale and tint
//	KHR_materials_unlit              unlit base colour and alpha
//
// Indexed Draco triangles, meshopt views and Basis Universal images use
// the embedded WebAssembly decoders with Node.js at bake time. Model
// nodes retain perspective and orthographic cameras. Anisotropy, sheen
// and volume use the scalar and absorption fields of the baked material.
// Dropped layer details, other scenes and ignored extensions warn.
// Remote URIs and unsupported required extensions fail.
// TestGLTFSupportMatrix covers these cases.
//
// Single-submesh meshes with at least [LODMinTriangles] triangles get
// meshlets and a level-of-detail chain. Set [GLTFSettings.NoLOD] to
// disable both.
//
// # glTF morph targets
//
// A mesh's targets bake with its vertices ([assets.MorphTarget]): POSITION,
// NORMAL and, where the mesh has authored tangents, TANGENT, dense or
// sparse. They take the names in the mesh's extras.targetNames, or
// "target/<i>" with a warning. The model's nodes carry the names and the
// weights at rest, and its animations a track per target of every weights
// channel. LODs and meshlets are built from the base shape; they share its
// vertices, so the targets move them too.
//
// # glTF units and axes
//
// glTF and the engine agree (§3): right-handed, +Y up, -Z forward,
// metres, counter-clockwise front faces, UV origin at the top left. The
// "scale" setting multiplies positions, node translations and explicit light
// ranges for sources authored at another scale.
//
// # Hostile glTF files
//
// Before reading anything sized by the file, the importer checks element
// counts against the limits table, every accessor's count and extent
// against its buffer view, index ranges, a whole-file vertex budget
// (primitives may share accessors), node references, and rejects node
// cycles and nodes with two parents. Errors wrap assets.ErrCorrupt,
// assets.ErrLimit or assets.ErrUnsupported. A Git LFS pointer file gives an
// error that says to run git lfs pull. FuzzGLTFImport fuzzes the whole
// path.
//
// # glTF determinism
//
// The output bytes depend only on the source, its settings and the files
// it reads (rule W9): geometry math rounds every product explicitly so no
// CPU fuses it into an FMA, and texture baking is integer-only.
package bake
