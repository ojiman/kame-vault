// Package pluginsafety checks that plugins keep to the plugin rules (design §5.3).
package pluginsafety

import "errors"

// Violation is one broken rule.
type Violation struct {
	Plugin string // folder name under the plugins directory
	File   string
	Reason string
}

// Check inspects every plugin folder under pluginsDir. registered holds the
// IDs of the plugins listed in the registry.
func Check(pluginsDir string, registered []string) ([]Violation, error) {
	return nil, errors.New("not implemented")
}
