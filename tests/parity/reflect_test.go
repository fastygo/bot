package parity

import (
	"encoding/json"
	"reflect"
	"strings"
)

var (
	marshalerType   = reflect.TypeFor[json.Marshaler]()
	unmarshalerType = reflect.TypeFor[json.Unmarshaler]()
)

// isCustom reports whether t encodes itself (a union or a number-or-string id): its JSON shape is not its fields.
func isCustom(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Interface {
		return false
	}
	return t.Implements(marshalerType) || reflect.PointerTo(t).Implements(marshalerType) || reflect.PointerTo(t).Implements(unmarshalerType)
}

// jsonKind is the JSON shape of a Go type: string, integer, number, boolean, object, array<…>, any (an interface or
// a self-encoding type).
func jsonKind(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if isCustom(t) {
		return "any"
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array<" + jsonKind(t.Elem()) + ">"
	case reflect.Struct, reflect.Map:
		return "object"
	}
	return "any"
}

// kindsCompatible: equal shapes, or one side is "any" (at any array depth).
func kindsCompatible(a, b string) bool {
	if a == b || a == "any" || b == "any" {
		return true
	}
	ia, ib := strings.HasPrefix(a, "array<"), strings.HasPrefix(b, "array<")
	if ia && ib {
		return kindsCompatible(a[6:len(a)-1], b[6:len(b)-1])
	}
	return false
}

// jsonFields maps JSON names to fields, flattening embedded structs.
func jsonFields(t reflect.Type) map[string]reflect.StructField {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	out := map[string]reflect.StructField{}
	if t.Kind() != reflect.Struct {
		return out
	}
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if !f.IsExported() || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			for k, v := range jsonFields(f.Type) {
				out[k] = v
			}
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = f
	}
	return out
}

// structElem returns the plain struct behind pointers and slices, or nil for scalars and self-encoding types.
func structElem(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || isCustom(t) {
		return nil
	}
	return t
}
