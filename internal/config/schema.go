package config

import (
	"encoding/json"
	"reflect"
	"strings"
)

// Schema returns the JSON Schema for the config file, generated from the structs above so the two
// cannot drift (a test compares it with schema/config.schema.json).
func Schema() ([]byte, error) {
	s := typeSchema(reflect.TypeOf(Config{}), reflect.ValueOf(*Default()))
	s["$schema"] = "http://json-schema.org/draft-07/schema#"
	s["$id"] = SchemaURL
	s["title"] = "ccpulse config"
	return marshal(s)
}

func typeSchema(t reflect.Type, def reflect.Value) map[string]any {
	switch t.Kind() {
	case reflect.Struct:
		props := map[string]any{}
		addProps(t, def, props)
		return map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	case reflect.Map:
		s := map[string]any{"type": "object"}
		if t.Elem().Kind() != reflect.Interface {
			s["additionalProperties"] = typeSchema(t.Elem(), reflect.Zero(t.Elem()))
		}
		return s
	case reflect.Slice:
		return map[string]any{"type": "array", "items": typeSchema(t.Elem(), reflect.Zero(t.Elem()))}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int:
		return map[string]any{"type": "integer"}
	case reflect.Float64:
		return map[string]any{"type": "number"}
	}
	return map[string]any{}
}

func addProps(t reflect.Type, def reflect.Value, props map[string]any) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous {
			addProps(f.Type, def.Field(i), props)
			continue
		}
		s := typeSchema(f.Type, def.Field(i))
		if d := f.Tag.Get("doc"); d != "" {
			s["description"] = d
		}
		if e := f.Tag.Get("enum"); e != "" {
			target := s
			if f.Type.Kind() == reflect.Slice {
				target = s["items"].(map[string]any)
			}
			target["enum"] = strings.Split(e, ",")
		}
		if f.Type.Kind() != reflect.Struct && jsonName(f) != "$schema" {
			s["default"] = def.Field(i).Interface()
		}
		props[jsonName(f)] = s
	}
}

func marshal(v any) ([]byte, error) {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(v)
	return []byte(b.String()), err
}

// JSON renders c the way `ccpulse init` and `ccpulse config` print it.
func (c *Config) JSON() ([]byte, error) { return marshal(c) }
