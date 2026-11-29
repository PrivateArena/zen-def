package mimeapps

import (
	"errors"
	"fmt"
	"os"
	"sort"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// Owner is the provenance of a value: which file wrote it and what role that
// file plays. Ours says this tool would write that file (the user registry, or
// the session shadow on opt-in) — everything else is somebody else's config.
type Owner struct {
	Path string
	Kind xdg.LayerKind
	Ours bool
}

// String is the badge the UI prints.
func (o Owner) String() string {
	if o.Path == "" {
		return "nothing set"
	}
	return fmt.Sprintf("%s (%s)", o.Path, o.Kind)
}

// Hints is the caller's way of telling this package something about the world
// it cannot read for itself, without an import cycle: internal/desktop owns the
// application catalog, and mimeapps must not depend on it (§4).
type Hints struct {
	// ClaimedBy lists the app ids that claim a type, in the order a consumer
	// would try them (the mimeinfo.cache order, F19). nil ⇒ no Implicit map.
	ClaimedBy func(t mime.Type) []string
	// ExecProblem returns a non-empty, human-readable reason why the desktop id
	// cannot actually be launched (F20: GLib silently ignores an explicit
	// default whose Exec target is missing and reports another app). nil ⇒ no
	// EXEC_MISSING warning.
	ExecProblem func(id string) string
}

// View is the answer to "what opens this type, and why".
type View struct {
	// Default holds ONLY explicit defaults — a line some registry file really
	// contains (D14). First hit wins per normalised type, highest layer first.
	Default map[mime.Type]Value
	// Added is the [Added Associations] list per type, lossless (F8).
	Added map[mime.Type][]string
	// Implicit is what a consumer would pick with nothing set — shown, never
	// written, never pre-selected (F21). Empty without Hints.ClaimedBy.
	Implicit map[mime.Type]string
	// Sources names the file that decided each type (defaults first, then the
	// association list), so the UI can print provenance.
	Sources map[mime.Type]Owner
	// Notes are things the UI should say: a shadow layer, a section we keep but
	// do not honour, a layer we could not read.
	Notes []string
}

// Merge reads every registry layer of e (xdg.Env.RegistryLayers, highest
// precedence first) and folds them into one view.
//
// Rules: first hit wins per NORMALISED type (F23); no parent inheritance —
// neither GLib nor xdg-mime inherits a text/plain default from text/*, verified
// in phase 3; nothing is filtered out, because an id whose Exec is dead is
// still the explicit default the file names (F20); a type that only appears in
// [Default Applications] is a first-class row (F23, Mimic could not list or fix
// one). Missing files are normal and not an error.
func Merge(e xdg.Env, h Hints) (*View, error) {
	v := &View{
		Default:  map[mime.Type]Value{},
		Added:    map[mime.Type][]string{},
		Implicit: map[mime.Type]string{},
		Sources:  map[mime.Type]Owner{},
	}
	var errs []error

	for _, layer := range e.RegistryLayers() {
		// RegistryLayers already applied Root to the path. A missing layer is
		// normal (plan §5.1: the layer is kept for provenance, not because the
		// file has to exist).
		fi, err := os.Stat(layer.Path)
		if err != nil {
			continue
		}
		if fi.IsDir() {
			v.Notes = append(v.Notes, fmt.Sprintf("skipped %s: not a file", layer.Path))
			continue
		}
		d, err := Load(layer.Path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", layer.Path, err))
			v.Notes = append(v.Notes, fmt.Sprintf("could not read %s: %v", layer.Path, err))
			continue
		}
		owner := Owner{Path: layer.Path, Kind: layer.Kind, Ours: layer.Writable}
		if layer.Kind == xdg.LayerShadowRegistry {
			v.Notes = append(v.Notes, fmt.Sprintf(
				"%s is the session desktop registry: it overrides mimeapps.list for both GLib and xdg-mime (F7, F22)",
				layer.Path))
		}
		v.absorb(d, owner)
	}

	if h.ClaimedBy != nil {
		for t := range v.union() {
			if ids := h.ClaimedBy(t); len(ids) > 0 {
				v.Implicit[t] = ids[0]
			}
		}
	}
	if len(errs) > 0 {
		return v, errors.Join(errs...)
	}
	return v, nil
}

// absorb folds one parsed document into the view. Earlier layers win.
func (v *View) absorb(d *Doc, owner Owner) {
	removed := false
	for i := range d.lines {
		l := &d.lines[i]
		if l.kind != kindKey {
			if l.kind == kindSection && (sameSection(l.val, SectionRemoved) || sameSection(l.val, SectionDeleted)) {
				removed = true
			}
			continue
		}
		t := mime.Type(normKey(l.key))
		switch {
		case sameSection(l.group, SectionDefaults):
			if _, dup := v.Default[t]; dup {
				continue // a lower layer cannot win
			}
			ids, term, _ := splitList(l.val)
			v.Default[t] = Value{IDs: ids, Raw: l.val, Term: term, Owner: owner}
			v.Sources[t] = owner
		case sameSection(l.group, SectionAdded):
			ids, _, _ := splitList(l.val)
			// The Open With list is a union: the highest layer's order comes
			// first and lower layers may only add ids that are not there yet.
			got := v.Added[t]
			for _, id := range ids {
				if !containsString(got, id) {
					got = append(got, id)
				}
			}
			v.Added[t] = got
			if _, ok := v.Sources[t]; !ok {
				v.Sources[t] = owner
			}
		default:
			// An unknown group, or a key outside any group: kept verbatim by
			// the document, ignored here (GLib ignores it too).
		}
	}
	if removed {
		v.Notes = append(v.Notes, fmt.Sprintf(
			"%s has a [Removed/Deleted Associations] section: it is preserved byte-for-byte but not applied — GLib honours it, xdg-mime ignores it (F8)",
			d.Path))
	}
}

// union is every type the view knows about, for the Implicit pass.
func (v *View) union() map[mime.Type]bool {
	out := map[mime.Type]bool{}
	for t := range v.Default {
		out[t] = true
	}
	for t := range v.Added {
		out[t] = true
	}
	return out
}

// Types lists every type with an explicit default, normalised, sorted — the
// rows the UI can build from the registry alone (F23: orphan defaults count).
func (v *View) Types() []mime.Type {
	out := make([]mime.Type, 0, len(v.Default))
	for t := range v.Default {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// ExplicitDefault is the value plus owner for one type, normalised by the
// caller. ok is false when no file says anything (the UI must then show the
// implicit value as a guess, never as a choice — F21).
func (v *View) ExplicitDefault(t mime.Type) (Value, bool) {
	val, ok := v.Default[mime.Normalize(t)]
	return val, ok
}

func containsString(hay []string, needle string) bool {
	for _, h := range hay {
		if h == needle {
			return true
		}
	}
	return false
}
