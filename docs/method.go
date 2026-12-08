package docs

type Method struct {
	Id          string      `yaml:"id,omitempty"`
	Description string      `yaml:"description,omitempty"`
	Traits      []string    `yaml:"traits,omitempty"`
	Security    *Security   `yaml:"security,omitempty"`
	Params      Params      `yaml:"params,omitempty"`
	Headers     Params      `yaml:"headers,omitempty"`
	Body        TypedSchema `yaml:"body,omitempty"`
	Responses   Responses   `yaml:"responses,omitempty"`
}
