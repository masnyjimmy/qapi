package docs

type Document struct {
	Info             Info                      `yaml:"info"`
	Servers          []Server                  `yaml:"servers"`
	Tags             []Tag                     `yaml:"tags,omitempty"`
	Schemas          map[string]Schema         `yaml:"schemas,omitempty"`
	SecuritySchemes  map[string]SecurityScheme `yaml:"securitySchemes,omitempty"`
	Traits           Traits                    `yaml:"traits,omitempty"`
	DefaultResponses Responses                 `yaml:"defaultResponses,omitempty"`
	DefaultSecurity  []string                  `yaml:"defaultSecurity,omitempty"`
	Paths            Paths                     `yaml:"paths,omitempty"`
}
