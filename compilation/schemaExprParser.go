package compilation

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Schema expression grammar
//
//	expr     = base { array }
//	base     = "null"
//	         | scalar [ "?" ] [ "(" params ")" ]
//	         | "<" name ">" [ "?" ]
//	scalar   = "boolean" | "string" | "integer" | "number"
//	array    = "[" [ arrparam { "," arrparam } ] "]" [ "?" ]
//	arrparam = "*"            unique items
//	         | N              max items
//	         | [N] ":" [N]    min:max items (either side optional)
//
// A "?" always makes the thing immediately to its left nullable:
//
//	string?       string or null
//	string[]      array of string
//	string?[]     array of (string or null)
//	string[]?     (array of string) or null
//	string?[]?    (array of (string or null)) or null
//	<Foo>?[*]     unique array of (Foo or null)
//	string[][]    array of array of string
//
// Scalar params (inside "(...)", comma separated, quote aware):
//
//	$email        format
//	"text"        string default
//	42 / 1.5 / true / false / null   default (must match the type)
//	0:10  0<10  10>0  <10  10<  >0   range (see parseRange)

const refPrefix = "#/components/schemas/"

// ---------------------------------------------------------------------------
// Parser
// ---------------------------------------------------------------------------

type exprParser struct {
	src string
	pos int
}

func (p *exprParser) eof() bool { return p.pos >= len(p.src) }

func (p *exprParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *exprParser) accept(c byte) bool {
	if !p.eof() && p.src[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *exprParser) errorf(format string, args ...any) error {
	return fmt.Errorf("invalid schema expression %q (at offset %d): %s",
		p.src, p.pos, fmt.Sprintf(format, args...))
}

func (p *exprParser) wrap(err error) error {
	return fmt.Errorf("invalid schema expression %q: %w", p.src, err)
}

func isIdentChar(c byte) bool {
	return c == '_' ||
		(c >= '0' && c <= '9') ||
		(c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z')
}

func (p *exprParser) readIdent() string {
	start := p.pos
	for !p.eof() && isIdentChar(p.src[p.pos]) {
		p.pos++
	}
	return p.src[start:p.pos]
}

// readParams consumes "(...)" and returns the inside. Parentheses inside
// double-quoted strings do not count, and \" escapes are respected.
func (p *exprParser) readParams() (string, error) {
	p.pos++ // consume '('
	start := p.pos
	inQuote := false

	for ; p.pos < len(p.src); p.pos++ {
		switch c := p.src[p.pos]; {
		case c == '\\' && inQuote:
			p.pos++ // skip the escaped character
		case c == '"':
			inQuote = !inQuote
		case c == ')' && !inQuote:
			params := p.src[start:p.pos]
			p.pos++ // consume ')'
			return params, nil
		}
	}

	return "", p.errorf("missing closing ')'")
}

func (p *exprParser) parseBase() (SchemaOrRef, error) {
	// <Reference>[?]
	if p.accept('<') {
		name := p.readIdent()
		if name == "" {
			return SchemaOrRef{}, p.errorf("expected reference name after '<'")
		}
		if !p.accept('>') {
			return SchemaOrRef{}, p.errorf("expected '>' after reference name")
		}

		if p.accept('?') {
			return NewNullableSchemaRef(refPrefix + name), nil
		}
		return NewSchemaRef(refPrefix + name), nil
	}

	// scalar types
	typ := p.readIdent()
	switch typ {
	case "":
		return SchemaOrRef{}, p.errorf("expected a type or <Reference>")
	case "null":
		return NewSchemaDef(Schema{Type: SchemaNull}), nil
	case "boolean", "string", "integer", "number":
	default:
		return SchemaOrRef{}, p.errorf("unknown type %q", typ)
	}

	nullable := p.accept('?')

	var params string
	if p.peek() == '(' {
		var err error
		if params, err = p.readParams(); err != nil {
			return SchemaOrRef{}, err
		}
	}

	schema, err := parseScalarSchema(typ, nullable, params)
	if err != nil {
		return SchemaOrRef{}, p.wrap(err)
	}
	return NewSchemaDef(schema), nil
}

// parseArray consumes one "[...]" and an optional trailing "?" and wraps items.
func (p *exprParser) parseArray(items SchemaOrRef) (SchemaOrRef, error) {
	p.pos++ // consume '['

	end := strings.IndexByte(p.src[p.pos:], ']')
	if end < 0 {
		return SchemaOrRef{}, p.errorf("missing closing ']'")
	}

	schema := Schema{Type: SchemaArray, Items: &items}
	if err := applyArrayParams(&schema, p.src[p.pos:p.pos+end]); err != nil {
		return SchemaOrRef{}, p.wrap(err)
	}
	p.pos += end + 1 // consume ']'

	// '?' AFTER ']' makes this array nullable. ('?' BEFORE '[' already
	// belonged to the element and was consumed by parseBase / previous array.)
	schema.nullable = p.accept('?')

	return NewSchemaDef(schema), nil
}

func parseSchema(expr string) (SchemaOrRef, error) {
	p := &exprParser{src: strings.TrimSpace(expr)}

	out, err := p.parseBase()
	if err != nil {
		return SchemaOrRef{}, err
	}

	for p.peek() == '[' {
		if out, err = p.parseArray(out); err != nil {
			return SchemaOrRef{}, err
		}
	}

	if !p.eof() {
		return SchemaOrRef{}, p.errorf("unexpected %q", p.src[p.pos:])
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Array params: [*] [5] [2:5] [2:] [:5] [*,2:5]
// ---------------------------------------------------------------------------

func parseOptUint(s string) (*uint, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseUint(s, 10, 0)
	if err != nil {
		return nil, fmt.Errorf("invalid size %q", s)
	}
	return new(uint(v)), nil
}

// parseArraySize: "N" means max N items, "A:B" means min A / max B,
// and either side of ':' may be omitted.
func parseArraySize(expr string) (lo, hi *uint, err error) {
	left, right, isRange := strings.Cut(expr, ":")

	if !isRange {
		n, err := parseOptUint(left)
		if err != nil {
			return nil, nil, err
		}
		return nil, n, nil
	}

	lo, err = parseOptUint(left)
	if err != nil {
		return nil, nil, err
	}
	hi, err = parseOptUint(right)
	if err != nil {
		return nil, nil, err
	}

	if lo == nil && hi == nil {
		return nil, nil, errors.New("size range needs at least one bound")
	}
	if lo != nil && hi != nil && *lo > *hi {
		return nil, nil, fmt.Errorf("min items (%d) is greater than max items (%d)", *lo, *hi)
	}
	return lo, hi, nil
}

func applyArrayParams(schema *Schema, params string) error {
	sizeSet := false

	for _, param := range splitParams(params) {
		if param == "*" {
			schema.UniqueItems = true
			continue
		}

		if sizeSet {
			return fmt.Errorf("array size given more than once (%q)", param)
		}
		lo, hi, err := parseArraySize(param)
		if err != nil {
			return fmt.Errorf("array parameter %q: %w", param, err)
		}
		schema.MinItems, schema.MaxItems = lo, hi
		sizeSet = true
	}

	return nil
}

// ---------------------------------------------------------------------------
// Scalar params: ($format, "default", 5, 0:10, ...)
// ---------------------------------------------------------------------------

// splitParams splits on commas that are outside double quotes and drops empties.
func splitParams(s string) []string {
	var out []string
	add := func(part string) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}

	start := 0
	inQuote := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuote {
				i++ // skip escaped char
			}
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				add(s[start:i])
				start = i + 1
			}
		}
	}
	add(s[start:])

	return out
}

func parseScalarSchema(typ string, nullable bool, params string) (Schema, error) {
	out := Schema{
		Type:     SchemaType(typ),
		nullable: nullable,
	}

	for _, param := range splitParams(params) {
		var err error

		// Classify by shape. Quoted strings must be checked first so that a
		// default like "12:30" is not mistaken for a range.
		switch {
		case strings.HasPrefix(param, "$"):
			err = parseFormat(&out, param[1:])
		case strings.HasPrefix(param, `"`):
			err = parseDefault(&out, param)
		case strings.ContainsAny(param, "<>:"):
			err = parseRange(&out, param)
		default:
			err = parseDefault(&out, param)
		}

		if err != nil {
			return Schema{}, fmt.Errorf("parameter %q: %w", param, err)
		}
	}

	return out, nil
}

func parseFormat(s *Schema, format string) error {
	if format == "" {
		return errors.New("empty format")
	}
	s.Format = format
	return nil
}

func parseDefault(s *Schema, p string) error {
	if p == "null" {
		s.Default = new(any(nil))
		return nil
	}

	switch s.Type {
	case SchemaInteger:
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid integer default value: %s", p)
		}
		s.Default = new(any(int(v)))

	case SchemaNumber:
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return fmt.Errorf("invalid number default value: %s", p)
		}
		s.Default = new(any(v))

	case SchemaBoolean:
		switch p {
		case "true":
			s.Default = new(any(true))
		case "false":
			s.Default = new(any(false))
		default:
			return fmt.Errorf("invalid boolean default value: %s", p)
		}

	case SchemaString:
		if !strings.HasPrefix(p, `"`) {
			return fmt.Errorf("string default must be double-quoted: %s", p)
		}
		v, err := strconv.Unquote(p) // handles \" and other escapes
		if err != nil {
			return fmt.Errorf("invalid string default value: %s", p)
		}
		s.Default = new(any(v))

	default:
		return fmt.Errorf("cannot set default for type: %s", s.Type)
	}

	return nil
}

// parseRange handles (same semantics as before):
//
//	a:b  a<b   -> minimum a, maximum b
//	a>b        -> maximum a, minimum b
//	<b   :b    -> maximum b
//	a<   a:    -> minimum a
//	>b         -> minimum b
//	a>         -> maximum a
func parseRange(s *Schema, param string) error {
	idx := strings.IndexAny(param, "<>:")
	if idx == -1 {
		return errors.New("range operator not found")
	}

	var left, right *int

	if idx > 0 {
		v, err := strconv.ParseInt(strings.TrimSpace(param[:idx]), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid range bound %q", param[:idx])
		}
		left = new(int(v))
	}

	if idx < len(param)-1 {
		v, err := strconv.ParseInt(strings.TrimSpace(param[idx+1:]), 10, 64)
		if err != nil {
			return fmt.Errorf("invalid range bound %q", param[idx+1:])
		}
		right = new(int(v))
	}

	if left == nil && right == nil {
		return errors.New("range needs at least one bound")
	}

	lo, hi := left, right // '<' and ':'
	if param[idx] == '>' {
		lo, hi = right, left
	}

	switch s.Type {
	case SchemaInteger, SchemaNumber:
		s.Minimum, s.Maximum = lo, hi
	case SchemaString:
		// on a string, a range constrains its length
		var err error
		if s.MinLength, err = toLength(lo); err != nil {
			return err
		}
		if s.MaxLength, err = toLength(hi); err != nil {
			return err
		}
	default:
		return fmt.Errorf("range is not supported for type %s", s.Type)
	}
	return nil
}

func toLength(n *int) (*uint, error) {
	if n == nil {
		return nil, nil
	}
	if *n < 0 {
		return nil, fmt.Errorf("length cannot be negative: %d", *n)
	}
	return new(uint(*n)), nil
}

// ---------------------------------------------------------------------------
// Context substitution
// ---------------------------------------------------------------------------

var contextVarRegex = regexp.MustCompile(`#\w+`)

// ParseSchemaWithContext replaces #name tokens with context["name"] and then
// parses the result. Unknown #tokens are left untouched (and will fail parsing
// with a clear error rather than being half-substituted).
func ParseSchemaWithContext(expr string, context map[string]string) (SchemaOrRef, error) {
	expr = contextVarRegex.ReplaceAllStringFunc(expr, func(m string) string {
		if v, ok := context[m[1:]]; ok {
			return v
		}
		return m
	})

	return parseSchema(expr)
}
