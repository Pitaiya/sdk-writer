// Package field names the keys of service.yaml and of the frontmatter of the
// context documents, so that no key is spelled out twice in the code.
package field

// Keys of service.yaml.
const (
	SchemaVersion = "schema_version"
	ID            = "id"
	Kind          = "kind"
	Stack         = "stack"
	Interfaces    = "interfaces"
	Dependencies  = "dependencies"
	Criticality   = "criticality"
	Context       = "context"
	DocsDir       = "docs_dir"
	AI            = "ai"
	// Scanners belongs to the parrot, which reads it from service.yaml.
	Scanners = "scanners"
)

// Keys of the ai block of service.yaml.
const (
	Mode            = "mode"
	MinCriticality  = "min_criticality"
	CooldownMinutes = "cooldown_minutes"
	MaxOpenPRs      = "max_open_prs"
	AllowedAlerts   = "allowed_alerts"
	ExcludedPaths   = "excluded_paths"
)

// Keys of the frontmatter of a context document. SchemaVersion and ID are
// shared with service.yaml.
const (
	Type      = "type"
	Title     = "title"
	Service   = "service"
	Tags      = "tags"
	Owners    = "owners"
	Status    = "status"
	Links     = "links"
	Alerts    = "alerts"
	Interface = "interface"
	Direction = "direction"
	Spec      = "spec"
)
