package docs

import (
	"fmt"

	"github.com/goccy/go-yaml"
)

const SecurityNone = "none"

type SecurityType string

const (
	SecurityTypeHttp          SecurityType = "http"
	SecurityTypeApiKey        SecurityType = "apiKey"
	SecurityTypeOpenIDConnect SecurityType = "openIdConnect"
)

type SecurityScheme struct {
	Type        SecurityType `yaml:"type"`
	Description string       `yaml:"description,omitempty"`

	// type: http
	Scheme string `yaml:"scheme,omitempty"`
	Format string `yaml:"format,omitempty"`

	// type: apiKey
	In   string `yaml:"in,omitempty"`
	Name string `yaml:"name,omitempty"`

	// type: openIdConnect
	URL string `yaml:"url,omitempty"`
}

type Security struct {
	None         bool
	Requirements []string
}

func (s *Security) UnmarshalYAML(data []byte) error {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return err
	}

	switch v := raw.(type) {
	case string:
		if v != SecurityNone {
			return fmt.Errorf("security: expoected %q or list of schemes, got %q", SecurityNone, v)
		}
		*s = Security{None: true}
		return nil

	case []any:
		if len(v) == 0 {
			return fmt.Errorf("security: list is empty, use %q for public endpoints", SecurityNone)
		}

		reqs := make([]string, 0, len(v))
		for i, item := range v {
			str, ok := item.(string)
			if !ok || str == "" {
				return fmt.Errorf("security: item %d must be a scheme name, got %v", i, item)
			}
			reqs = append(reqs, str)
		}
		*s = Security{Requirements: reqs}
		return nil
	default:
		return fmt.Errorf("security: expected %q or a list of schemes, got %T", SecurityNone, raw)
	}
}
