package bake

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Warning describes a content limitation independently of delivery policy.
// These fields are stored with the cached bake. They must not contain host
// paths, timestamps or target-specific decisions about severity.
type Warning struct {
	Code    string `json:"code"`
	Element string `json:"element"`
	Reason  string `json:"reason"`
	Action  string `json:"action"`
}

const (
	OptionalExtension      = "gltf.optional_extension"
	MaterialExtension      = "gltf.material_extension"
	GLTFLoss               = "gltf.loss"
	TextureSettingsWarning = "texture.settings"
	ImporterWarning        = "importer.warning"
	MaterialXFile          = "materialx.file"  // a file that is missing or cannot be read
	MaterialXNode          = "materialx.node"  // a node that is dropped or simplified
	MaterialXInput         = "materialx.input" // an input that is dropped or simplified
)

// Diagnostic describes an import failure or a warning on a baked source.
// Errors always block delivery. A project may promote individual warnings.
type Diagnostic struct {
	Path     string `json:"path"`
	Importer string `json:"importer"`
	Severity string `json:"severity"`
	Warning
}

type requiredExtension string

func (e requiredExtension) Error() string {
	return fmt.Sprintf("%s: required extension %s is not supported", assets.ErrUnsupported, string(e))
}

func (e requiredExtension) Unwrap() error { return assets.ErrUnsupported }

// Diagnostics snapshots the last bake in source order. Call after BakeAll
// or Objects, including when one or more sources failed.
func (b *Baker) Diagnostics() []Diagnostic {
	var result []Diagnostic
	for _, s := range b.allSources() {
		s.mu.Lock()
		d := Diagnostic{Path: s.path, Importer: s.imp.Name()}
		if s.err != nil {
			d.Severity = "error"
			d.Warning = Warning{Code: "importer.failed", Element: "source", Reason: s.err.Error(), Action: "Correct the source and its import settings, then bake again."}
			var ext requiredExtension
			if errors.As(s.err, &ext) {
				d.Code = "gltf.required_extension"
				d.Element = string(ext)
				d.Action = "Export a supported representation of the required feature before packaging."
			}
			result = append(result, d)
		} else if s.current {
			d.Severity = "warning"
			for _, w := range s.warnings {
				d.Warning = w
				result = append(result, d)
			}
		}
		s.mu.Unlock()
	}
	return result
}

func warningMessages(warnings []Warning) []string {
	var messages []string
	for _, w := range warnings {
		messages = append(messages, w.Reason)
	}
	return messages
}
