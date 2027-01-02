package assets

import "fmt"

// ChunkBlob holds the bytes of a [KindBlob] asset.
var ChunkBlob = TagOf("BLOB")

// BlobFormatVersion is the version of the blob format.
const BlobFormatVersion = 1

// Blob is opaque baked bytes: data whose format belongs to another plugin.
type Blob struct{ Data []byte }

// Kind returns [KindBlob].
func (*Blob) Kind() Kind { return KindBlob }

// EncodeBlob returns the bake container of data under guid.
func EncodeBlob(guid GUID, data []byte) []byte {
	c := &Container{Kind: KindBlob, FormatVersion: BlobFormatVersion, GUID: guid}
	c.Add(ChunkBlob, data)
	return c.Encode()
}

// Scene is a binary baked scene: a container of [KindScene] whose chunks
// and format version belong to the world plugin. This package only checks
// the container; the world plugin decodes the chunks.
type Scene struct{ Container *Container }

// Kind returns [KindScene].
func (*Scene) Kind() Kind { return KindScene }

// Asset is a decoded baked asset: *[Texture], *[Mesh], *[Material],
// *[Shader], *[Model], *[Scene] or *[Blob].
type Asset interface{ Kind() Kind }

// Decode decodes any baked asset. Large byte payloads (vertices, indices,
// mips, blob and scene chunks) alias b, which must not change afterwards.
func Decode(b []byte, lim Limits) (GUID, Asset, error) {
	c, err := DecodeContainer(b, lim)
	if err != nil {
		return GUID{}, nil, err
	}
	want := map[Kind]uint32{
		KindTexture: TextureFormatVersion, KindMesh: MeshFormatVersion, KindMaterial: MaterialFormatVersion,
		KindShader: ShaderFormatVersion, KindModel: ModelFormatVersion, KindBlob: BlobFormatVersion,
	}
	if v, ok := want[c.Kind]; ok && c.FormatVersion != v && !(c.Kind == KindMesh && c.FormatVersion >= oldestMeshFormatVersion && c.FormatVersion < v) {
		return GUID{}, nil, fmt.Errorf("%w: %s format version %d (this binary reads %d)", ErrVersion, c.Kind, c.FormatVersion, v)
	}
	var a Asset
	switch c.Kind {
	case KindTexture:
		a, err = textureFromContainer(c, lim)
	case KindMesh:
		a, err = meshFromContainer(c, lim)
	case KindMaterial:
		a, err = materialFromContainer(c, lim)
	case KindShader:
		a, err = shaderFromContainer(c, lim)
	case KindModel:
		a, err = modelFromContainer(c, lim)
	case KindScene:
		a = &Scene{Container: c}
	case KindBlob:
		var data []byte
		if data, err = c.MustChunk(ChunkBlob); err == nil {
			a = &Blob{Data: data}
		}
	}
	if err != nil {
		return GUID{}, nil, err
	}
	return c.GUID, a, nil
}

// Encode returns the bake container of a under guid. A *Scene's container
// is encoded with guid as its GUID.
func Encode(guid GUID, a Asset) ([]byte, error) {
	switch v := a.(type) {
	case *Texture:
		return EncodeTexture(guid, v), nil
	case *Mesh:
		return EncodeMesh(guid, v), nil
	case *Material:
		return EncodeMaterial(guid, v), nil
	case *Shader:
		return EncodeShader(guid, v), nil
	case *Model:
		return EncodeModel(guid, v), nil
	case *Blob:
		return EncodeBlob(guid, v.Data), nil
	case *Scene:
		c := *v.Container
		c.Kind, c.GUID = KindScene, guid
		return c.Encode(), nil
	}
	return nil, fmt.Errorf("%w: cannot encode %T", ErrKind, a)
}
