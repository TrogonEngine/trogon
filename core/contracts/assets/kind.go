package assets

import "fmt"

// Kind is the type of a baked asset. It is stored in every bake container
// header, so its values never change.
type Kind uint16

// Asset kinds.
const (
	KindInvalid  Kind = 0
	KindTexture  Kind = 1 // [Texture]
	KindMesh     Kind = 2 // [Mesh]
	KindMaterial Kind = 3 // [Material]
	KindShader   Kind = 4 // [Shader]: WGSL with its includes expanded
	KindModel    Kind = 5 // [Model]: a node hierarchy from a glTF scene
	KindScene    Kind = 6 // a binary baked scene; its chunks belong to the world plugin
	KindBlob     Kind = 7 // opaque bytes in one chunk ([ChunkBlob])
	numKinds          = 8
)

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { return k > KindInvalid && k < numKinds }

func (k Kind) String() string {
	switch k {
	case KindTexture:
		return "texture"
	case KindMesh:
		return "mesh"
	case KindMaterial:
		return "material"
	case KindShader:
		return "shader"
	case KindModel:
		return "model"
	case KindScene:
		return "scene"
	case KindBlob:
		return "blob"
	}
	return fmt.Sprintf("Kind(%d)", uint16(k))
}

// ParseKind returns the kind named s, as [Kind.String] writes it.
func ParseKind(s string) (Kind, bool) {
	for k := Kind(1); k < numKinds; k++ {
		if k.String() == s {
			return k, true
		}
	}
	return KindInvalid, false
}

// MarshalText implements encoding.TextMarshaler.
func (k Kind) MarshalText() ([]byte, error) {
	if !k.Valid() {
		return nil, fmt.Errorf("assets: invalid kind %d", uint16(k))
	}
	return []byte(k.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler.
func (k *Kind) UnmarshalText(b []byte) error {
	v, ok := ParseKind(string(b))
	if !ok {
		return fmt.Errorf("assets: unknown kind %q", b)
	}
	*k = v
	return nil
}
