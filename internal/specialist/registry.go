package specialist

import (
	"fmt"
	"slices"
	"strings"
)

// Registry holds every known specialist by name, built-ins seeded first and
// file-backed scopes layered over them in the order given to Load.
type Registry struct {
	byName map[string]Manifest
}

// Load builds a registry from the built-in manifests plus dirs, in priority
// order: a later directory overrides an earlier one for the same name, and
// any directory overrides the built-ins.
//
// A broken manifest fails the whole load: silently dropping a specialist
// would turn a typo into a vanished capability.
func Load(dirs ...string) (*Registry, error) {
	r := &Registry{byName: map[string]Manifest{}}
	builtins, err := Builtins()
	if err != nil {
		return nil, err
	}
	for _, m := range builtins {
		r.byName[m.Name] = m
	}
	for _, dir := range dirs {
		if strings.TrimSpace(dir) == "" {
			continue
		}
		files, err := readManifestFiles(dir)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			data, err := f.data()
			if err != nil {
				return nil, fmt.Errorf("specialist: %s: %w", f.path, err)
			}
			m, err := Parse(f.path, data)
			if err != nil {
				return nil, fmt.Errorf("specialist: %w", err)
			}
			r.byName[m.Name] = m
		}
	}
	return r, nil
}

// BuiltinsOnly returns a registry with just the compiled-in specialists, for
// callers without filesystem scopes (tests, engines without a project).
func BuiltinsOnly() *Registry {
	r := &Registry{byName: map[string]Manifest{}}
	for _, m := range mustBuiltins() {
		r.byName[m.Name] = m
	}
	return r
}

// Resolve returns the manifest for name with its extends chain applied: an
// empty field inherits from the base, a set field replaces it.
func (r *Registry) Resolve(name string) (Manifest, error) {
	return r.resolve(name, 0)
}

func (r *Registry) resolve(name string, depth int) (Manifest, error) {
	if depth > maxExtendsDepth {
		return Manifest{}, fmt.Errorf("specialist %q: extends chain deeper than %d", name, maxExtendsDepth)
	}
	base, ok := r.byName[name]
	if !ok {
		return Manifest{}, fmt.Errorf("specialist: unknown specialist %q (available: %s)", name, r.Describe())
	}
	if base.Extends == "" {
		return base, nil
	}
	if base.Extends == name {
		return Manifest{}, fmt.Errorf("specialist %q extends itself", name)
	}
	parent, err := r.resolve(base.Extends, depth+1)
	if err != nil {
		return Manifest{}, fmt.Errorf("specialist %q: %w", name, err)
	}
	if parent.Name == name {
		return Manifest{}, fmt.Errorf("specialist %q extends itself", name)
	}
	out := parent
	out.Name = base.Name
	if base.Description != "" {
		out.Description = base.Description
	}
	if base.Model != "" {
		out.Model = base.Model
	}
	if len(base.Tools) > 0 {
		out.Tools = slices.Clone(base.Tools)
	}
	if base.Prompt != "" {
		out.Prompt = base.Prompt
	}
	out.Extends = ""
	return out, nil
}

// Get returns the raw (unresolved) manifest for name.
func (r *Registry) Get(name string) (Manifest, bool) {
	m, ok := r.byName[name]
	return m, ok
}

// Names returns every specialist id, sorted.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.byName))
	for name := range r.byName {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// Describe renders one "name: description" line per specialist, sorted —
// the listing embedded in the agent_spawn tool schema.
func (r *Registry) Describe() string {
	lines := make([]string, 0, len(r.byName))
	for _, name := range r.Names() {
		lines = append(lines, name+": "+r.byName[name].Description)
	}
	return strings.Join(lines, "; ")
}
