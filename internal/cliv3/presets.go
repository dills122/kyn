package cliv3

import (
	"embed"
	"fmt"
	"slices"
	"strings"
)

// presetFiles holds the starter configs, one presets/<name>.yaml per preset.
// Their text is the preset section of docs/design/v3/06-cutover.md.
//
//go:embed presets/*.yaml
var presetFiles embed.FS

// presetNames returns the preset names in sorted order.
func presetNames() []string {
	return []string{"api", "iac", "proto", "web-ui"}
}

// presetConfig returns the starter config of the named preset.
func presetConfig(name string) ([]byte, error) {
	if !slices.Contains(presetNames(), name) {
		return nil, fmt.Errorf("invalid --preset %q; expected one of %s", name, strings.Join(presetNames(), ", "))
	}
	return presetFiles.ReadFile("presets/" + name + ".yaml")
}
