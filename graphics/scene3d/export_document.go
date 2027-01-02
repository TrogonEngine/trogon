package scene3d

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"

	"github.com/qmuntal/gltf"
)

// qmuntal/gltf omits an all-zero scale, which glTF readers interpret as
// unit scale. A matrix cannot replace TRS on an animation target. Keep
// the explicit scale on collapsed TRS nodes even before a clip starts.
func encodeScene(w io.Writer, doc *gltf.Document, binaryFile bool) error {
	type fields gltf.Node
	type explicitTRS struct {
		*fields
		Matrix *[16]float64 `json:"matrix,omitempty"`
	}
	var nodes []any
	for i, n := range doc.Nodes {
		if n.Scale != ([3]float64{}) || n.Matrix != ([16]float64{}) {
			continue
		}
		if nodes == nil {
			nodes = make([]any, len(doc.Nodes))
			for j, node := range doc.Nodes {
				nodes[j] = node
			}
		}
		nodes[i] = explicitTRS{fields: (*fields)(n)}
	}
	if nodes == nil {
		enc := gltf.NewEncoder(w)
		enc.AsBinary = binaryFile
		return enc.Encode(doc)
	}
	// The scene writer always generates a single embedded buffer.
	if len(doc.Buffers) != 1 || doc.Buffers[0].URI != "" {
		return errors.New("scene3d: expected one internal scene buffer")
	}
	buf := doc.Buffers[0]
	if !binaryFile {
		buf.EmbeddedResource()
	}
	data, err := json.Marshal(struct {
		*gltf.Document
		Nodes []any `json:"nodes"`
	}{doc, nodes})
	if err != nil {
		return err
	}
	if !binaryFile {
		_, err = w.Write(data)
		return err
	}
	if buf.ByteLength > len(buf.Data) {
		return io.ErrShortBuffer
	}
	for len(data)%4 != 0 {
		data = append(data, ' ')
	}
	padding := (-buf.ByteLength) & 3
	size := uint64(buf.ByteLength) + uint64(padding)
	total := 28 + uint64(len(data)) + size
	if total > 1<<32-1 {
		return errors.New("scene3d: GLB exceeds 4 GiB")
	}
	header := [5]uint32{0x46546c67, 2, uint32(total), uint32(len(data)), 0x4e4f534a}
	if err = binary.Write(w, binary.LittleEndian, header); err != nil {
		return err
	}
	if _, err = w.Write(data); err != nil {
		return err
	}
	chunk := [2]uint32{uint32(size), 0x004e4942}
	if err = binary.Write(w, binary.LittleEndian, chunk); err != nil {
		return err
	}
	if _, err = w.Write(buf.Data[:buf.ByteLength]); err != nil {
		return err
	}
	if padding != 0 {
		_, err = w.Write(make([]byte, padding))
	}
	return err
}
