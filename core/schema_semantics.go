package core

import "strings"

// checkSemantics runs at registration. The hot path only counts separators
// in validated names and compares integers, including all 64 flag bits.
func (f *FieldSchema) checkSemantics() string {
	if f.Reference != "" {
		if f.Kind != KindUUID {
			return "a reference requires a uuid field"
		}
		if f.Reference != "entity" {
			kind, asset := strings.CutPrefix(f.Reference, "asset:")
			if !asset || !validStableName(kind, '_') {
				return "reference must be entity or asset:<type>"
			}
		}
	}
	if f.Colour && f.Kind != KindVec3 && f.Kind != KindVec4 {
		return "a linear colour requires a vec3 or vec4 field"
	}
	if f.Enum == "" && f.Flags == "" {
		return ""
	}
	if f.Kind != KindUint {
		return "enum and flags require a uint field"
	}
	if f.Enum != "" && f.Flags != "" {
		return "enum and flags are mutually exclusive"
	}
	names := f.Enum
	if f.Flags != "" {
		names = f.Flags
		if strings.Count(names, "|") >= 64 {
			return "flags cannot exceed 64 bits"
		}
	}
	seen := make(map[string]bool)
	for name := range strings.SplitSeq(names, "|") {
		if !validChoiceName(name) || seen[name] {
			return "enum and flag names must be unique lowercase snake_case words"
		}
		seen[name] = true
	}
	return ""
}

// Choice names may have numeric segments, e.g. layer_32.
func validChoiceName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			if i == len(s)-1 || s[i-1] == '_' {
				return false
			}
		} else if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
