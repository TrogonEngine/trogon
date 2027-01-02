package sceneprofile

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Megabytes formats decimal MB exactly. One byte is 0.000001 MB.
// Do not round via float64, even when the input is a large byte counter.
func Megabytes(bytes uint64) string {
	const unit = 1_000_000
	whole := strconv.FormatUint(bytes/unit, 10)
	if bytes%unit == 0 {
		return whole
	}
	tail := strconv.FormatUint(unit+bytes%unit, 10)[1:]
	return whole + "." + strings.TrimRight(tail, "0")
}

func mb(n uint64) json.Number { return json.Number(Megabytes(n)) }

func (h HeapBlocks) MarshalJSON() ([]byte, error) {
	type raw HeapBlocks
	return json.Marshal(struct {
		raw
		Total          json.Number `json:"block_mb"`
		Components     json.Number `json:"component_block_mb"`
		Shared         json.Number `json:"shared_block_mb"`
		PossiblyPacked json.Number `json:"possibly_packed_mb"`
	}{raw(h), mb(h.Bytes), mb(h.ComponentBytes), mb(h.SharedBytes), mb(h.MayPackBytes)})
}

func (o Object) MarshalJSON() ([]byte, error) {
	type raw Object
	return json.Marshal(struct {
		raw
		Data       json.Number `json:"ram_mb"`
		Exclusive  json.Number `json:"exclusive_ram_mb"`
		Shared     json.Number `json:"shared_ram_mb"`
		Components json.Number `json:"component_mb"`
		Upload     json.Number `json:"gpu_upload_mb"`
	}{raw(o), mb(o.RAM), mb(o.ExclusiveRAM), mb(o.SharedRAM), mb(o.ComponentBytes), mb(o.GPU)})
}

func (r Resource) MarshalJSON() ([]byte, error) {
	type raw Resource
	return json.Marshal(struct {
		raw
		Data   json.Number `json:"ram_mb"`
		Upload json.Number `json:"gpu_upload_mb"`
	}{raw(r), mb(r.RAM), mb(r.GPU)})
}
