package compilation

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/goccy/go-yaml"
)

type SchemaType string

const (
	SchemaNull    SchemaType = "null"
	SchemaBoolean SchemaType = "boolean"
	SchemaInteger SchemaType = "integer"
	SchemaNumber  SchemaType = "number"
	SchemaString  SchemaType = "string"
	SchemaArray   SchemaType = "array"
	SchemaObject  SchemaType = "object"
)

type Property struct {
	Name   string
	Schema SchemaOrRef
}

type Properties []Property

type Schema struct {
	Type SchemaType `json:"type" yaml:"type"`

	Properties Properties   `json:"properties,omitempty" yaml:"properties,omitempty"`
	Items      *SchemaOrRef `json:"items,omitempty" yaml:"items,omitempty"`

	nullable bool // `json:"nullable,omitempty" yaml:"nullable,omitempty"`

	Default *any `json:"default,omitempty" yaml:"default,omitempty"`

	Required []string `json:"required,omitempty" yaml:"required,omitempty"`

	Format string `json:"format,omitempty" yaml:"format,omitempty"`

	Enum []string `json:"enum,omitempty" yaml:"enum,omitempty"`

	UniqueItems bool `json:"uniqueItems,omitempty" yaml:"uniqueItems,omitempty"`

	Minimum *int `json:"minimum,omitempty" yaml:"minimum,omitempty"`
	Maximum *int `json:"maximum,omitempty" yaml:"maximum,omitempty"`

	MinLength *uint `json:"minLength,omitempty" yaml:"minLength,omitempty"`
	MaxLength *uint `json:"maxLength,omitempty" yaml:"maxLength,omitempty"`

	MinItems *uint `json:"minItems,omitempty" yaml:"minItems,omitempty"`
	MaxItems *uint `json:"maxItems,omitempty" yaml:"maxItems,omitempty"`

	Examples []any `json:"examples,omitempty" yaml:"examples,omitempty"`
}

// SchemaOrRef holds either an inline Schema or a $ref string.
//
// Nullability of an inline Schema lives in Schema.nullable; for a $ref there is
// no Schema to put it on, so SchemaOrRef.nullable is used instead (refs only).
// Both are rendered the same way: oneOf: [ {type: null}, <inner> ].
type SchemaOrRef struct {
	value    any
	nullable bool // only meaningful when value is a ref (string)
}

func (SchemaOrRef) IsEmpty() bool { return false }
func (SchemaOrRef) IsZero() bool  { return false }

func NewSchemaRef(ref string) SchemaOrRef {
	return SchemaOrRef{
		value: ref,
	}
}

// NewNullableSchemaRef is a $ref that also accepts null.
func NewNullableSchemaRef(ref string) SchemaOrRef {
	return SchemaOrRef{
		value:    ref,
		nullable: true,
	}
}

func NewSchemaDef(schema Schema) SchemaOrRef {
	return SchemaOrRef{
		value: schema,
	}
}

// nullableOneOf wraps inner as: oneOf: [ {type: null}, inner ].
func nullableOneOf(inner any) map[string]any {
	return map[string]any{
		"oneOf": []any{
			map[string]string{"type": string(SchemaNull)},
			inner,
		},
	}
}

func (p Properties) MarshalYAML() (any, error) {
	s := make(yaml.MapSlice, 0, len(p))

	for _, el := range p {
		s = append(s, yaml.MapItem{
			Key:   el.Name,
			Value: el.Schema,
		})
	}

	return s, nil
}

// Schema renders its own nullability, so it comes out right whether it is
// marshaled directly or through SchemaOrRef. The local `plain` type has the same
// fields and tags but none of the methods, which avoids infinite recursion.

func (t Schema) MarshalYAML() (any, error) {
	type plain Schema

	if t.nullable {
		// produce: oneOf: [ {type: "null"}, <schema-without-nullable> ]
		t.nullable = false
		return nullableOneOf(plain(t)), nil
	}

	return plain(t), nil
}

func (t Schema) MarshalJSON() ([]byte, error) {
	type plain Schema

	if t.nullable {
		// produce: {"oneOf":[{"type":"null"}, <schema-without-nullable>]}
		t.nullable = false
		return json.Marshal(nullableOneOf(plain(t)))
	}

	return json.Marshal(plain(t))
}

func (t SchemaOrRef) MarshalYAML() (any, error) {
	if t.value == nil {
		return nil, nil
	}

	switch v := t.value.(type) {
	case string:
		ref := map[string]string{"$ref": v}
		if t.nullable {
			return nullableOneOf(ref), nil
		}
		return ref, nil
	case Schema:
		return v.MarshalYAML()
	default:
		return nil, fmt.Errorf("invalid SchemaOrRef value type: %T", v)
	}
}

func (p Properties) MarshalJSON() ([]byte, error) {
	buf := bytes.NewBuffer(nil)

	buf.WriteByte('{')

	for idx, el := range p {
		name, err := json.Marshal(el.Name)
		if err != nil {
			return nil, err
		}

		buf.Write(name)

		buf.WriteByte(':')

		schema, err := json.Marshal(el.Schema)
		if err != nil {
			return nil, err
		}

		buf.Write(schema)

		if idx != (len(p) - 1) {
			buf.WriteByte(',')
		}
	}

	buf.WriteByte('}')

	return buf.Bytes(), nil
}

func (t SchemaOrRef) MarshalJSON() ([]byte, error) {
	switch v := t.value.(type) {
	case string:
		// reference object: {"$ref": "..."}, wrapped in oneOf if nullable
		ref := map[string]string{"$ref": v}
		if t.nullable {
			return json.Marshal(nullableOneOf(ref))
		}
		return json.Marshal(ref)
	case Schema:
		return v.MarshalJSON() // handles nullable
	default:
		return nil, fmt.Errorf("invalid SchemaOrRef value type: %T", t.value)
	}
}

// func (t *SchemaOrRef) UnmarshalJSON(data []byte) error {
// 	// Try to unmarshal as reference first
// 	var refObj struct {
// 		Ref string `json:"$ref"`
// 	}
// 	if err := json.Unmarshal(data, &refObj); err == nil && refObj.Ref != "" {
// 		t.value = refObj.Ref
// 		return nil
// 	}

// 	// Otherwise, unmarshal as Schema
// 	var schema Schema
// 	if err := json.Unmarshal(data, &schema); err != nil {
// 		return err
// 	}
// 	t.value = schema
// 	return nil
// }

func (t SchemaOrRef) IsRef() bool {
	_, ok := t.value.(string)
	return ok
}

// IsNullable reports whether the value accepts null, for both refs and inline schemas.
func (t SchemaOrRef) IsNullable() bool {
	switch v := t.value.(type) {
	case string:
		return t.nullable
	case Schema:
		return v.nullable
	default:
		return false
	}
}

func (t SchemaOrRef) GetRef() (string, bool) {
	ref, ok := t.value.(string)
	return ref, ok
}

func (t SchemaOrRef) GetSchema() (Schema, bool) {
	schema, ok := t.value.(Schema)
	return schema, ok
}

type TypedSchema struct {
	Schema SchemaOrRef `json:"schema" yaml:"schema"`
}
