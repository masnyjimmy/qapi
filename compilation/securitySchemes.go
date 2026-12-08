package compilation

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/masnyjimmy/qapi/docs"
)

// SecurityScheme is an entry of components.securitySchemes.
type SecurityScheme struct {
	Type             string `yaml:"type" json:"type"`
	Description      string `yaml:"description,omitempty" json:"description,omitempty"`
	Scheme           string `yaml:"scheme,omitempty" json:"scheme,omitempty"`
	BearerFormat     string `yaml:"bearerFormat,omitempty" json:"bearerFormat,omitempty"`
	In               string `yaml:"in,omitempty" json:"in,omitempty"`
	Name             string `yaml:"name,omitempty" json:"name,omitempty"`
	OpenIDConnectURL string `yaml:"openIdConnectUrl,omitempty" json:"openIdConnectUrl,omitempty"`
}

// SecurityRequirement maps a scheme name to its scopes (or roles for non
// OAuth2 schemes). The slice must be non-nil so it is written as [] and not null.
type SecurityRequirement map[string][]string

// name or name(scope,scope,...)
var securityRequirementExpr = regexp.MustCompile(`^([A-Za-z0-9._-]+)(?:\(\s*([^()]+?)\s*\))?$`)

func parseSecurityRequirement(expr string) (name string, scopes []string, err error) {
	groups := securityRequirementExpr.FindStringSubmatch(strings.TrimSpace(expr))
	if groups == nil {
		return "", nil, fmt.Errorf("invalid security requirement %q, expected: name[(scope,scope...)]", expr)
	}

	name = groups[1]
	scopes = []string{}

	if groups[2] != "" {
		for scope := range strings.SplitSeq(groups[2], ",") {
			scope = strings.TrimSpace(scope)
			if scope == "" {
				return "", nil, fmt.Errorf("invalid security requirement %q: empty scope", expr)
			}
			scopes = append(scopes, scope)
		}
	}

	return name, scopes, nil
}

// CompileSecuritySchemes fills components.securitySchemes.
func (c *CompileContext) CompileSecuritySchemes() error {
	if len(c.in.SecuritySchemes) == 0 {
		return nil
	}

	c.out.Components.SecuritySchemes = make(map[string]SecurityScheme, len(c.in.SecuritySchemes))

	for name, in := range c.in.SecuritySchemes {
		out := SecurityScheme{
			Type:        string(in.Type),
			Description: in.Description,
		}

		switch in.Type {
		case docs.SecurityTypeHttp:
			if in.Scheme == "" {
				return fmt.Errorf("security scheme %q: type http requires scheme", name)
			}
			out.Scheme = in.Scheme
			out.BearerFormat = in.Format

		case docs.SecurityTypeApiKey:
			if in.Name == "" {
				return fmt.Errorf("security scheme %q: type apiKey requires name", name)
			}
			switch in.In {
			case "header", "query", "cookie":
			default:
				return fmt.Errorf("security scheme %q: in must be header, query or cookie, got %q", name, in.In)
			}
			out.In = in.In
			out.Name = in.Name

		case docs.SecurityTypeOpenIDConnect:
			if in.URL == "" {
				return fmt.Errorf("security scheme %q: type openIdConnect requires url", name)
			}
			out.OpenIDConnectURL = in.URL

		default:
			return fmt.Errorf("security scheme %q: unknown type %q (expected http, apiKey or openIdConnect)", name, in.Type)
		}

		c.out.Components.SecuritySchemes[name] = out
	}

	return nil
}

// resolveSecurityList turns raw entries ("bearerAuth(admin)") into OpenAPI
// requirements and checks that every scheme exists.
func (c *CompileContext) resolveSecurityList(exprs []string) ([]SecurityRequirement, error) {
	out := make([]SecurityRequirement, 0, len(exprs))

	for _, expr := range exprs {
		name, scopes, err := parseSecurityRequirement(expr)
		if err != nil {
			return nil, err
		}
		if _, ok := c.in.SecuritySchemes[name]; !ok {
			return nil, fmt.Errorf("unknown security scheme %q (define it under securitySchemes)", name)
		}
		out = append(out, SecurityRequirement{name: scopes})
	}

	return out, nil
}

// ParseDefaultSecurity sets the root `security`, which applies to every
// operation that doesn't carry its own. Run it after CompileSecuritySchemes.
func (c *CompileContext) ParseDefaultSecurity() error {
	if len(c.in.DefaultSecurity) == 0 {
		return nil
	}

	reqs, err := c.resolveSecurityList(c.in.DefaultSecurity)
	if err != nil {
		return fmt.Errorf("defaultSecurity: %w", err)
	}

	c.defaultSecurity = reqs
	c.out.Security = reqs
	return nil
}

// resolveSecurity returns the operation-level `security`.
//
// The method's own value wins, then the nearest path above it. If neither is
// set, nil is returned: the operation is left without the key and the root
// `security` (defaultSecurity) applies. "none" becomes a pointer to an empty
// list, which is emitted as `security: []` and overrides the default.
func (c *CompileContext) resolveSecurity(method, inherited *docs.Security) (*[]SecurityRequirement, error) {
	sec := method
	if sec == nil {
		sec = inherited
	}
	if sec == nil {
		return nil, nil
	}

	if sec.None {
		empty := []SecurityRequirement{}
		return &empty, nil
	}

	reqs, err := c.resolveSecurityList(sec.Requirements)
	if err != nil {
		return nil, err
	}
	return &reqs, nil
}
