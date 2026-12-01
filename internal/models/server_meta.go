package models

// ServerMeta describes this MCP server instance so that agents connected to
// multiple adb-link deployments can tell them apart. It is configured with an
// optional "server:" block inside a users document (auth.yaml); a zero value
// falls back to the built-in defaults.
type ServerMeta struct {
	Name        string `json:"name,omitempty" yaml:"name,omitempty"`
	Title       string `json:"title,omitempty" yaml:"title,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
	Environment string `json:"environment,omitempty" yaml:"environment,omitempty"`
	Role        string `json:"role,omitempty" yaml:"role,omitempty"`
	Intro       string `json:"intro,omitempty" yaml:"intro,omitempty"`
	// Instructions is free-form text appended verbatim to the generated
	// MCP initialize instructions.
	Instructions string `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	// IncludeCapabilities controls whether the generated instructions embed
	// the datasource catalog, tool inventory and usage conventions. Defaults
	// to true when nil.
	IncludeCapabilities *bool `json:"include_capabilities,omitempty" yaml:"include_capabilities,omitempty"`
}

// CapabilitiesEnabled reports whether the auto-generated capability section
// should be included.
func (m *ServerMeta) CapabilitiesEnabled() bool {
	if m == nil || m.IncludeCapabilities == nil {
		return true
	}
	return *m.IncludeCapabilities
}
