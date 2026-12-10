package docs

import (
	"errors"
	"fmt"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
)

// string or object, parsed in compiler

type Property struct {
	Name   string
	Schema Schema
}

type Enum []string

type Properties []Property

type Schema struct {
	Value any
}

func (s *Schema) UnmarshalYAML(data []byte) error {
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return fmt.Errorf("failed to parse schema: %w", err)
	}

	if len(file.Docs) != 1 || file.Docs[0].Body == nil {
		return fmt.Errorf("schema: expected exacly one non-empty YAML document")
	}

	v, err := schemaFromNode(file.Docs[0].Body)
	if err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	s.Value = v
	return nil
}

func schemaFromNode(node ast.Node) (any, error) {
	switch n := node.(type) {
	case *ast.MappingNode:
		return propertiesFromNodes(n.Values)

	case *ast.MappingValueNode:
		return propertiesFromNodes([]*ast.MappingValueNode{n})
	case *ast.SequenceNode:
		enum := make(Enum, 0, len(n.Values))
		for i, item := range n.Values {
			str, err := scalarString(item)
			if err != nil {
				return nil, fmt.Errorf("enum item %d: %w", i, err)
			}
			enum = append(enum, str)
		}
		return enum, nil
	case *ast.NullNode:
		return nil, errAt(node, "schema must be a string, list, or object, got null")

	default:
		return scalarString(node)
	}

}

func propertiesFromNodes(values []*ast.MappingValueNode) (Properties, error) {
	props := make(Properties, 0, len(values))
	for _, kv := range values {
		name, err := scalarString(kv.Key)
		if err != nil {
			return nil, fmt.Errorf("property key: %w", err)
		}

		schema, err := schemaFromNode(kv.Value)
		if err != nil {
			return nil, fmt.Errorf("property %q: %w", name, err)
		}

		props = append(props, Property{
			Name:   name,
			Schema: Schema{Value: schema},
		})
	}
	return props, nil
}

func scalarString(node ast.Node) (string, error) {
	switch node.(type) {
	case *ast.MappingNode, *ast.MappingValueNode, *ast.SequenceNode:
		return "", errAt(node, "expected a scalar value")
	}
	var str string
	if err := yaml.NodeToValue(node, &str); err != nil {
		return "", errAt(node, "expected a string: %v", err)
	}
	return str, nil
}

func errAt(node ast.Node, format string, args ...any) error {
	msg := fmt.Sprintf(format, args...)
	if tk := node.GetToken(); tk != nil && tk.Position != nil {
		return fmt.Errorf("line %d, column %d: %s", tk.Position.Line, tk.Position.Column, msg)
	}
	return errors.New(msg)
}
