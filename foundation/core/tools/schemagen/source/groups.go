package source

import (
	"fmt"
	"go/ast"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// A group reserves an ID offset for a nested record. A repeated group uses
// the same record at each stride. The scene, undo and game keep addressing
// each leaf by one stable ID, including entity references and array fields.
func recordFields(st *ast.StructType, sc *scope, depth int, budget *int) ([]field, error) {
	if depth > 12 {
		return nil, fmt.Errorf("component groups are recursive or too deeply nested")
	}
	var fields []field
	for _, fl := range st.Fields.List {
		*budget--
		if *budget < 0 {
			return nil, fmt.Errorf("component expands to too many fields")
		}
		if len(fl.Names) != 1 {
			return nil, fmt.Errorf("every component field needs its own line with one name (embedded fields are not supported)")
		}
		name := fl.Names[0].Name
		var tag string
		if fl.Tag != nil {
			raw, _ := strconv.Unquote(fl.Tag.Value)
			tag = reflect.StructTag(raw).Get("god3")
		}
		if !hasGroup(tag) {
			f, err := parseField(fl, sc)
			if err != nil {
				return nil, fmt.Errorf("field %s: %w", name, err)
			}
			fields = append(fields, f)
			continue
		}
		group, err := expandGroup(fl, tag, sc, depth, budget)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", name, err)
		}
		fields = append(fields, group...)
	}
	return fields, nil
}

func expandGroup(fl *ast.Field, tag string, sc *scope, depth int, budget *int) ([]field, error) {
	kv, keys, err := parseKV(tag, ",")
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key != "group" && key != "id" && key != "stride" {
			return nil, fmt.Errorf("unexpected key %q on a group", key)
		}
	}
	if !ast.IsExported(fl.Names[0].Name) || kv["group"] == "" {
		return nil, fmt.Errorf("expected an exported record and a group name")
	}
	base, err := parseUint32(kv["id"], "group id")
	if err != nil {
		return nil, err
	}
	var count, stride uint32 = 1, 0
	typ := fl.Type
	arr, repeated := typ.(*ast.ArrayType)
	if repeated {
		count, err = parseUint32(exprString(arr.Len), "record count")
		if err != nil {
			return nil, err
		}
		stride, err = parseUint32(kv["stride"], "group stride")
		if err != nil {
			return nil, err
		}
		typ = arr.Elt
	} else if _, ok := kv["stride"]; ok {
		return nil, fmt.Errorf("only a fixed array of records takes stride")
	}
	sub := *sc
	if id, ok := typ.(*ast.Ident); ok {
		rec := sc.named[id.Name]
		typ, sub.imports = rec.expr, rec.imports
	}
	st, ok := typ.(*ast.StructType)
	if !ok || len(st.Fields.List) == 0 {
		return nil, fmt.Errorf("expected a nonempty local struct or fixed array of structs")
	}
	children, err := recordFields(st, &sub, depth+1, budget)
	if err != nil {
		return nil, err
	}
	extra := uint64(count-1) * uint64(len(children))
	if extra > uint64(*budget) {
		return nil, fmt.Errorf("component expands to too many fields")
	}
	*budget -= int(extra)
	var out []field
	for i := range count {
		goName, prefix := fl.Names[0].Name, kv["group"]
		if repeated {
			goName += fmt.Sprintf("[%d]", i)
			prefix += strconv.Itoa(int(i) + 1)
		}
		for _, child := range children {
			if repeated && uint32(child.schema.ID) > stride {
				return nil, fmt.Errorf("field %s exceeds stride %d", child.goName, stride)
			}
			id := uint64(base) + uint64(i)*uint64(stride) + uint64(child.schema.ID)
			if id > math.MaxUint32 {
				return nil, fmt.Errorf("field ID overflow")
			}
			child.schema.ID = core.FieldID(id)
			child.goName = goName + "." + child.goName
			child.schema.Name = prefix + "_" + child.schema.Name
			out = append(out, child)
		}
	}
	return out, nil
}

func hasGroup(tag string) bool {
	for part := range strings.SplitSeq(tag, ",") {
		if strings.HasPrefix(strings.TrimSpace(part), "group=") {
			return true
		}
	}
	return false
}
