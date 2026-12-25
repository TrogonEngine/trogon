// Package assets is the asset contract (§6, §11): asset GUIDs, the baked
// binary formats, the limits every decoder checks, the runtime
// [Registry] that loads assets by GUID, and the [VRAM] account the
// renderer reports into. plugins/assets implements the registry and the
// bake library; the renderer and the world plugin consume the formats
// through this package only.
//
// # GUIDs
//
// An asset is named by a [GUID], a UUID. A source file's GUID lives in
// its .meta sidecar and never changes when the file moves. A sub-asset
// (the meshes, materials and textures of a .glb) gets a version 8 UUID
// derived by [DeriveGUID] from its source's GUID, its kind and a name
// unique in the source: the first 16 bytes of
//
//	SHA-256("god3.asset.v1" 0x00 || parent GUID (16 bytes) || kind (u16 LE) || name)
//
// with the version and variant bits set, so re-importing gives the same
// GUIDs on every machine.
//
// # Container
//
// Every baked asset is one bake container: a fixed header, a chunk table
// and chunks. All integers are little-endian; floats are IEEE 754 binary32
// with NaN canonical (0x7fc00000) and -0 written as +0, so equal values
// bake to equal bytes.
//
//	Header, 64 bytes:
//	  0  [4]byte  magic "G3BK"
//	  4  u16      container version (1)
//	  6  u16      kind (Kind: 1 texture, 2 mesh, 3 material, 4 shader,
//	              5 model, 6 scene, 7 blob)
//	  8  u32      format version of the kind
//	 12  u32      chunk count
//	 16  [16]byte GUID
//	 32  u64      file size
//	 40  u32      CRC-32C (Castagnoli) of the header and chunk table,
//	              computed with this field zero
//	 44  [20]byte reserved, zero
//	Chunk table, 32 bytes per chunk, after the header:
//	  0  [4]byte  tag
//	  4  u32      flags (0)
//	  8  u64      offset from the start of the file
//	 16  u64      size
//	 24  u32      CRC-32C of the chunk's bytes
//	 28  u32      reserved, zero
//	Chunks follow in table order, each starting on a 64-byte boundary,
//	zero-padded between; the file ends at the last chunk's end.
//
// [DecodeContainer] checks all of it (magic, versions, size, kind,
// reserved bytes, counts against [Limits], CRCs, contiguous aligned
// offsets, no trailing bytes) before a kind decoder reads a chunk, and
// never allocates more than the input justifies. A newer container or
// format version is [ErrVersion]; anything malformed is [ErrCorrupt];
// a count over the limits is [ErrLimit]. Chunks alias the input, so a
// memory-mapped or pak-backed loader can hand out vertex data without a
// copy. Tags a decoder does not know are skipped, so a format can grow a
// chunk without a version bump; a changed layout bumps the version.
//
// Strings below are u32 length then UTF-8 bytes; GUIDs are 16 raw bytes.
//
// # Mesh (kind 2, format 1)
//
//	MESH  u16 vertex layout (VertexLayout bits), u8 index format
//	      (1 = u16, 2 = u32), u8 topology (0 = triangle list), u8 LOD count
//	      (1; decision 0018 leaves LOD out), u8 0, u16 0, u32 vertex
//	      count, AABB (6 f32: min xyz, max xyz), name
//	SUBM  u32 count, then per submesh: u32 first index, u32 index count,
//	      u32 material slot (index into MATS), AABB
//	MATS  u32 count, then material GUIDs (each submesh's default)
//	VTX0  interleaved vertices, attributes in VertexLayout bit order:
//	      position f32x3 @location(0), normal f32x3 @1, uv0 f32x2 @2,
//	      tangent f32x4 @3 (w = bitangent sign), uv1 f32x2 @4,
//	      colour f32x4 @5. [StandardLayout] (48 bytes) is
//	      gfx.MeshPosNormalUVTangent exactly, and with uv1 and colour
//	      (72 bytes) gfx.MeshPosNormalUVTangentUV1Color.
//	IDX0  indices; triangles are counter-clockwise front faces
//	MRPH  only with morph targets: u32 count, then per target: name, f32
//	      default weight, f32 position, normal and tangent scale, u32 moving
//	      vertex count n, n ascending vertex indices (u16 in a mesh of up to
//	      65536 vertices, else u32), and for each scale that is not zero n x
//	      i16x3 deltas in units of scale/32767. A component is within
//	      scale/65534 of its source, where scale is the largest component of
//	      the target
//
// # Texture (kind 1, format 1)
//
//	TEXH  u8 TextureFormat (1 RGBA8, 2 RGBA8 sRGB, 3 BC1, 4 BC1 sRGB,
//	      5 BC4, 6 BC5, 7 BC7, 8 BC7 sRGB, 9 ETC2 RGB8, 10 ETC2 RGB8
//	      sRGB, 11 ETC2 RGBA8, 12 ETC2 RGBA8 sRGB, 13 EAC R11, 14 EAC
//	      RG11, 15 ASTC 4x4, 16 ASTC 4x4 sRGB, 17 ASTC 6x6, 18 ASTC 6x6
//	      sRGB, 19 ASTC 8x8, 20 ASTC 8x8 sRGB), u8 flags (bit 0: BC5 or
//	      EAC RG11 normal map, Z reconstructed), u8 mip count, u8 0,
//	      u32 width, u32 height, name
//	MIPS  one chunk per mip level, largest first: rows of whole blocks
//	      ([TextureFormat.BlockSize] texels square) or RGBA8 texels, with
//	      no padding
//
// Block compression follows decision 0003 option A (BC1/4/5/7), the
// record's recommendation while it is open, for desktop targets, and
// ETC2, EAC and ASTC for mobile ones; [TextureFormat.Uncompressed] names
// the RGBA8 fallback a device without the format's sampling decodes to.
//
// # Material (kind 3, format 1)
//
//	MATL  name, shader name ("pbr" for the built-in metallic-roughness
//	      shader), u32 feature count and feature keys (sorted
//	      UPPER_SNAKE_CASE), base colour f32x4 (linear), metallic f32,
//	      roughness f32, emissive f32x3 (linear), normal scale f32,
//	      occlusion strength f32, u8 alpha mode (0 opaque, 1 mask,
//	      2 blend), alpha cutoff f32, u8 double sided, u8 slot count (5),
//	      then per slot (base colour, metallic-roughness, normal,
//	      occlusion, emissive): texture GUID (zero: unbound), u8 UV set,
//	      u8 mag, u8 min, u8 mip filter (0 linear, 1 nearest), u8 wrap U,
//	      u8 wrap V (0 repeat, 1 clamp, 2 mirror)
//
// The asset plugin owns the format and its loading; the renderer owns the
// shading ([Material.MaterialDesc] converts to the renderer's description).
//
// # Shader (kind 4, format 1)
//
//	SHDR  name, u32 file count, file paths (asset-root paths; index 0 is
//	      the shader itself, the rest its #includes)
//	WGSL  the WGSL source with #include expanded
//	LMAP  u32 line count, then per line of WGSL: u32 file index,
//	      u32 line in that file (1-based), so compile errors point at
//	      the file the author edits
//
// # Model (kind 5, format 1)
//
//	NODE  name, u32 node count, then per node in parent-before-child
//	      order: name, i32 parent (-1 for a root), translation f32x3,
//	      rotation f32x4 (x, y, z, w), scale f32x3, mesh GUID (zero: none),
//	      u32 count and material GUIDs (per-submesh overrides; zero uses
//	      the mesh's)
//	MRPH  only with morph targets: u32 count, then per node whose mesh has
//	      targets: u32 node, u32 count and the targets' names and f32 rest
//	      weights. Then per animation: u32 count and per track u32 node, u32
//	      target, u8 step, u32 count and f32 tick, f32 weight keys
//
// # Scene (kind 6) and blob (kind 7)
//
// A scene container's chunks and format version belong to the world
// plugin: this package checks the container and hands the chunks over
// ([Scene]). A blob is one BLOB chunk of raw bytes, for data whose format
// belongs to another plugin.
package assets
