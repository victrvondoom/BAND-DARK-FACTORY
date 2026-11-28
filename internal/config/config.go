// Package config loads `.band/factory.yaml`: the factory's name, its zones
// (with darkness ceilings), the band of agents, and policy overrides.
package config

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	"go.yaml.in/yaml/v3"

	"github.com/victrvondoom/band-dark-factory/internal/engine"
)

//go:embed rehearsal.yaml
var rehearsalYAML []byte

// Zone is one code area.
type Zone struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Paths       []string `yaml:"paths"`
	Ceiling     int      `yaml:"ceiling"`
	Risk        int      `yaml:"risk"`
}

// Agent is one band member.
type Agent struct {
	ID       string        `yaml:"id"`
	Name     string        `yaml:"name"`
	Vendor   string        `yaml:"vendor"`
	Model    string        `yaml:"model"`
	Roles    []engine.Role `yaml:"roles"`
	WIPLimit int           `yaml:"wip_limit"`
}

// Config is the whole factory definition.
type Config struct {
	Name   string         `yaml:"name"`
	Zones  []Zone         `yaml:"zones"`
	Agents []Agent        `yaml:"agents"`
	Policy engine.Policy  `yaml:"-"`
	Raw    map[string]any `yaml:"policy"`
}

var idRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// Parse reads YAML, applies policy overrides on top of the defaults and validates.
func Parse(b []byte) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("factory.yaml: %w", err)
	}
	p := engine.DefaultPolicy()
	if pa, ok := c.Raw["promote_after"].([]any); ok {
		p.PromoteAfter = nil
		for _, v := range pa {
			n, ok := v.(int)
			if !ok {
				return nil, fmt.Errorf("factory.yaml policy: promote_after must be whole numbers")
			}
			p.PromoteAfter = append(p.PromoteAfter, n)
		}
		delete(c.Raw, "promote_after")
	}
	if len(c.Raw) > 0 {
		var err error
		if p, err = p.ApplyPatch(normalize(c.Raw)); err != nil {
			return nil, fmt.Errorf("factory.yaml policy: %w", err)
		}
	}
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("factory.yaml policy: %w", err)
	}
	c.Policy = p
	return &c, c.Validate()
}

// Load reads `<dir>/.band/factory.yaml`.
func Load(dir string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, ".band", "factory.yaml"))
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Rehearsal is the built-in factory the simulator runs.
func Rehearsal() *Config {
	c, err := Parse(rehearsalYAML)
	if err != nil {
		panic("embedded rehearsal.yaml is invalid: " + err.Error())
	}
	return c
}

// RehearsalYAML is the embedded example, used by `band init`.
func RehearsalYAML() []byte { return rehearsalYAML }

// Validate checks ids, ranges and references.
func (c *Config) Validate() error {
	if c.Name == "" {
		return fmt.Errorf("factory.yaml: name is required")
	}
	if len(c.Zones) == 0 {
		return fmt.Errorf("factory.yaml: at least one zone is required")
	}
	seen := map[string]bool{}
	for _, z := range c.Zones {
		if !idRe.MatchString(z.ID) {
			return fmt.Errorf("zone id %q must be lowercase letters, digits or dashes", z.ID)
		}
		if seen["z:"+z.ID] {
			return fmt.Errorf("zone %q is defined twice", z.ID)
		}
		seen["z:"+z.ID] = true
		if z.Ceiling < 0 || z.Ceiling > engine.MaxLevel || z.Risk < 0 || z.Risk > engine.MaxLevel {
			return fmt.Errorf("zone %q: ceiling and risk must be 0..4", z.ID)
		}
		if len(z.Paths) == 0 {
			return fmt.Errorf("zone %q needs at least one path", z.ID)
		}
	}
	for _, a := range c.Agents {
		if !idRe.MatchString(a.ID) {
			return fmt.Errorf("agent id %q must be lowercase letters, digits or dashes", a.ID)
		}
		if seen["a:"+a.ID] {
			return fmt.Errorf("agent %q is defined twice", a.ID)
		}
		seen["a:"+a.ID] = true
		if a.Vendor == "" || len(a.Roles) == 0 {
			return fmt.Errorf("agent %q needs a vendor and at least one role", a.ID)
		}
		for _, r := range a.Roles {
			if r != engine.RoleArchitect && r != engine.RoleBuilder && r != engine.RoleInspector {
				return fmt.Errorf("agent %q: unknown role %q", a.ID, r)
			}
		}
	}
	return nil
}

// ZonePaths maps zone id to its globs.
func (c *Config) ZonePaths() map[string][]string {
	m := map[string][]string{}
	for _, z := range c.Zones {
		m[z.ID] = z.Paths
	}
	return m
}

// ZoneIDs lists zone ids, sorted.
func (c *Config) ZoneIDs() []string {
	var ids []string
	for _, z := range c.Zones {
		ids = append(ids, z.ID)
	}
	sort.Strings(ids)
	return ids
}

// yaml decodes ints as int; the policy patch expects float64 for numbers.
func normalize(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		switch n := v.(type) {
		case int:
			out[k] = float64(n)
		case int64:
			out[k] = float64(n)
		default:
			out[k] = v
		}
	}
	return out
}
