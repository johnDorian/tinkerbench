package app

import (
	"errors"

	"github.com/johnDorian/tinkerbench/fritzing/internal/enclosure"
	"github.com/johnDorian/tinkerbench/fritzing/internal/events"
	"github.com/johnDorian/tinkerbench/fritzing/internal/project"
	"github.com/johnDorian/tinkerbench/fritzing/internal/sketch"
)

// Enclosure builds the hand-off of a project: the circuit's physical objects with their sizes and
// openings, joined with the decisions in enclosure.json.
func (a *App) Enclosure(name string) (enclosure.Handoff, error) {
	s, res, err := a.sketchFor(name)
	if err != nil {
		return enclosure.Handoff{}, err
	}
	dec, err := a.readEnclosure(name)
	if err != nil {
		return enclosure.Handoff{}, err
	}
	cat, err := enclosure.Builtin()
	if err != nil {
		return enclosure.Handoff{}, err
	}
	return enclosure.Build(enclosure.Input{
		Sketch: name, SketchVersion: a.Store.SketchVersion(name), Summary: s.Describe(res),
		Res: res, Catalogue: cat, Decisions: dec,
	}), nil
}

// SetEnclosure merges a change into enclosure.json (see enclosure.Merge for its shape) and saves
// it, stamped with the current sketch version. It never renders.
func (a *App) SetEnclosure(name string, change []byte, by string) (project.Version, error) {
	if _, err := a.Store.Get(name); err != nil {
		return project.Version{}, err
	}
	s, res, err := a.sketchFor(name)
	if err != nil {
		return project.Version{}, err
	}
	known := map[string]bool{}
	for _, p := range s.Describe(res).Parts {
		known[p.Title] = true
	}
	dec, err := a.readEnclosure(name)
	if err != nil {
		return project.Version{}, err
	}
	cat, err := enclosure.Builtin()
	if err != nil {
		return project.Version{}, err
	}
	out, err := enclosure.Merge(dec, change, enclosure.Check{
		Catalogue: cat, Known: func(t string) bool { return known[t] }, SketchVersion: a.Store.SketchVersion(name),
	})
	if err != nil {
		return project.Version{}, err
	}
	content, err := out.Marshal()
	if err != nil {
		return project.Version{}, err
	}
	v, err := a.Store.WriteFile(name, project.EnclosureFile, string(content), by, "enclosure")
	if err == nil {
		a.Hub.Publish(events.Event{Kind: events.FileChanged, Project: name, File: project.EnclosureFile, Source: by})
	}
	return v, err
}

// readEnclosure reads enclosure.json; a project without one has no decisions yet.
func (a *App) readEnclosure(name string) (enclosure.Decisions, error) {
	src, err := a.Store.ReadFile(name, project.EnclosureFile)
	if errors.Is(err, project.ErrNotFound) {
		return enclosure.Decisions{}, nil
	}
	if err != nil {
		return enclosure.Decisions{}, err
	}
	return enclosure.ParseDecisions([]byte(src))
}

// sketchFor parses a project's sketch and makes its parts resolver.
func (a *App) sketchFor(name string) (*sketch.Sketch, *resolver, error) {
	src, err := a.Store.ReadFile(name, project.MainFile)
	if err != nil {
		return nil, nil, err
	}
	s, err := sketch.Parse(src)
	if err != nil {
		return nil, nil, err
	}
	res, err := a.resolver(name)
	if err != nil {
		return nil, nil, err
	}
	return s, res, nil
}
