// Package data embeds and validates the shared YAML gameplay configuration used
// by both the authoritative simulation server and the client HUD.
package data

import (
	"embed"
	"fmt"

	"github.com/nsgo-dev/game/pkg/ability"
	"github.com/nsgo-dev/game/pkg/stats"
	"go.yaml.in/yaml/v3"
)

//go:embed stats.yaml abilities.yaml classes.yaml
var embeddedFS embed.FS

// ClassDef defines a playable combat role and its starting tuning values.
type ClassDef struct {
	ID               string   `yaml:"id"`
	Name             string   `yaml:"name"`
	Role             string   `yaml:"role"`
	MaxHealth        float64  `yaml:"maxHealth"`
	MaxMana          float64  `yaml:"maxMana"`
	MoveSpeed        float64  `yaml:"moveSpeed"`
	ThreatMultiplier float64  `yaml:"threatMultiplier"`
	AccentHex        string   `yaml:"accentHex"`
	Abilities        []string `yaml:"abilities"`
}

// ClassCatalog is the root document of classes.yaml.
type ClassCatalog struct {
	Version int        `yaml:"version"`
	Classes []ClassDef `yaml:"classes"`
}

// Bundle holds all validated static game data tables loaded from embedded YAML.
type Bundle struct {
	Stats     *stats.File
	Abilities *ability.Set
	Classes   ClassCatalog
}

// Load parses and cross-validates all embedded YAML game data files.
func Load() (*Bundle, error) {
	statsRaw, err := embeddedFS.ReadFile("stats.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read stats.yaml: %w", err)
	}
	statsFile, err := stats.Parse(statsRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse stats.yaml: %w", err)
	}

	abilitiesRaw, err := embeddedFS.ReadFile("abilities.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read abilities.yaml: %w", err)
	}
	abilitySet, err := ability.Parse(abilitiesRaw)
	if err != nil {
		return nil, fmt.Errorf("data: parse abilities.yaml: %w", err)
	}

	classesRaw, err := embeddedFS.ReadFile("classes.yaml")
	if err != nil {
		return nil, fmt.Errorf("data: read classes.yaml: %w", err)
	}
	var classes ClassCatalog
	if err := yaml.Unmarshal(classesRaw, &classes); err != nil {
		return nil, fmt.Errorf("data: parse classes.yaml: %w", err)
	}
	if classes.Version != 1 || len(classes.Classes) == 0 {
		return nil, fmt.Errorf("data: invalid classes.yaml version %d or empty classes", classes.Version)
	}

	knownAbilities := make(map[string]struct{}, len(abilitySet.Abilities))
	for _, a := range abilitySet.Abilities {
		knownAbilities[a.ID] = struct{}{}
	}
	for _, c := range classes.Classes {
		if c.ID == "" || c.Name == "" || c.MaxHealth <= 0 || len(c.Abilities) != 4 {
			return nil, fmt.Errorf("data: invalid class %q", c.ID)
		}
		for _, ab := range c.Abilities {
			if _, ok := knownAbilities[ab]; !ok {
				return nil, fmt.Errorf("data: class %q references unknown ability %q", c.ID, ab)
			}
		}
	}

	return &Bundle{
		Stats:     statsFile,
		Abilities: abilitySet,
		Classes:   classes,
	}, nil
}

// ClassByIndex returns the class definition for an indexed class ID, falling
// back to the first class when out of range.
func (b *Bundle) ClassByIndex(index uint8) ClassDef {
	if int(index) < len(b.Classes.Classes) {
		return b.Classes.Classes[index]
	}
	return b.Classes.Classes[0]
}
