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
// same and missing .meta files without writing anything; tools/assetcheck
// runs it in tools/check.sh. Hidden paths (a name starting with '.') are
// skipped; the cache lives in <root>/.engine/bake by default.
//
// # Importers
//
// [DefaultImporters] are:
//
//	texture   .png .jpg .jpeg  -> Texture: mips averaged in linear light
//	                              for sRGB, BC7 / BC5 (normal maps) by
//	                              default (decision 0003 option A)
//	wgsl      .wgsl            -> Shader: #include expanded once per
//	                              file, with a line map for errors
//	material  .material        -> Material, from a JSON file
//	                              ([MaterialFile], schema_version 1)
//	wav       .wav             -> PCM blob with optional loop_start and loop_end
//	                              in source frames (exclusive end)
//	gltf      .glb .gltf       -> Model, Meshes, Materials, Textures
//	                              (see "glTF import" below)
//
// plus [RawImporter] for files baked as blobs. Formats that belong to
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
// source GUID, its canonical settings and its bytes. The manifest of a key
// lists the outputs (GUID, kind, name, object hash) and every dependency
// with its hash; a manifest is used only while all its dependencies still
// hash the same, so editing an #include re-bakes the shaders that read
// it. Objects are stored by content hash and written atomically (temp
// file, sync, rename), so a crash never leaves a torn object:
//
//	<cache>/objects/<aa>/<sha256>.g3b
//	<cache>/manifests/<key>.json
//
// Importers are deterministic (rule W9): integer-only texture code,
// explicitly rounded geometry math, canonical floats. Baking the same
// root twice gives byte-identical objects (TestDoubleBakeIsByteIdentical).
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
// An image used both as colour and as data is baked once per use. Images
// whose edges are not multiples of four are stored uncompressed (RGBA8),
// with a warning. Texture compression follows decision 0003 option A
// (recommended, open): BC1/4/5/7 with an uncompressed fallback.
//
// # glTF support matrix
//
// What the importer bakes, converts, drops with a warning or fails on is
// published in docs/guides/gltf-support.md (edge case §15.15: convert what
// can be converted, fail loudly on the rest). In short: triangles, the
// standard attributes, metallic-roughness materials and the default
// scene's node tree bake; strips and fans convert to lists; animations,
// skins, morph targets, cameras, TEXCOORD_1, COLOR_0, other scenes and
// unsupported optional extensions are dropped with a warning; external
// URIs and unsupported required extensions fail. TestGLTFSupportMatrix
// asserts every warning and failure the matrix promises; change the two
// together.
//
// Mesh LOD is not generated: decision 0018 is open and its recommendation
// (option B) leaves LOD out of Stage A; the mesh format reserves a LOD
// count for it.
//
// # glTF units and axes
//
// glTF and the engine agree (§3): right-handed, +Y up, -Z forward,
// metres, counter-clockwise front faces, UV origin at the top left. The
// "scale" setting multiplies positions and node translations for sources
// authored at another scale.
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
