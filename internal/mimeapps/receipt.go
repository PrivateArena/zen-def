package mimeapps

import (
	"fmt"
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// Receipt is what actually happened, as distinct from what was intended — the
// step every competitor skipped. Apply fills it by reading the registry back
// after the writes, so the UI can report an outcome instead of a hope (§5.4:
// "the UI reports the outcome, never the intent").
type Receipt struct {
	// Written are the files that really changed on disk, in the order applied.
	Written []string
	// Skipped are files in the list that were not written: unchanged, or any
	// file after the first failure.
	Skipped []string
	// Type is the type the plan was about ("" for a bare ApplyAll).
	Type mime.Type
	// Explicit is the value the registry now really holds for Type, exactly as
	// the winning file writes it. It may not be what we just wrote: a shadow
	// file can own the type (F22) or, after an unset, a lower layer re-appeared
	// (F26). "" when nothing is set any more.
	Explicit string
	// ExplicitOwner is the file that owns Explicit ("" when nothing does).
	ExplicitOwner string
	// Implicit is what a consumer would pick with no explicit default — the
	// guess the UI may show but must never write or pre-select (F21). It needs
	// Hints.ClaimedBy and is "" without it.
	Implicit string
	// Notes are the sentences the status line is built from: the reason for a
	// stop, a symlink write-through, "the shadow still wins".
	Notes []string
}

// WrittenCount is the number for "Done — N files written".
func (r Receipt) WrittenCount() int { return len(r.Written) }

// Apply writes the plan and then reads the registry back.
//
// A failure is returned together with the partial receipt: the earlier files in
// the list are on disk, the later ones are not, and Notes carries the os error
// text (§5.5: "Stopped at mimeinfo.cache: permission denied — …"). Verification
// runs either way, because "what is in force right now" is the question the user
// is asking after a failed write too.
func Apply(p *Plan) (Receipt, error) {
	if p == nil {
		return Receipt{}, fmt.Errorf("mimeapps: nil plan")
	}
	r, err := ApplyAll(p.Writes)
	r.Type = p.typ
	r.verify(p)
	return r, err
}

// verify re-merges the registry and fills the outcome fields.
func (r *Receipt) verify(p *Plan) {
	if r.Type == "" {
		// The plan named no single type — a cache rebuild, a helper write, a
		// registration. There is nothing to read back, and saying so in every
		// receipt would be noise.
		return
	}
	if p.env.ConfigHome == "" {
		// Say so rather than leaving the field empty and silent.
		if r.Explicit == "" {
			r.Notes = append(r.Notes, "no XDG_CONFIG_HOME to read the registry back from")
		}
		return
	}
	v, verr := Merge(p.env, p.hints)
	if verr != nil {
		r.Notes = append(r.Notes, fmt.Sprintf("could not re-read the registry: %v", verr))
	}

	want, intent := p.planTarget()
	if val, ok := v.ExplicitDefault(r.Type); ok {
		r.Explicit = val.Raw
		r.ExplicitOwner = val.Owner.Path
	}
	if id, ok := v.Implicit[r.Type]; ok {
		r.Implicit = id
	}

	switch intent {
	case intentUntouched:
		// This plan never named a [Default Applications] line: an
		// [Added Associations] edit, or a cache/helper rewrite. The value and
		// its owner above are still what the registry really says, and the
		// status line quotes them — but there is no verdict to give about a
		// default this change did not touch, and calling it "unset" would be a
		// lie.
	case intentSet:
		switch {
		case r.Explicit == want:
			// Exactly what we wrote, from the file we write. Nothing to say.
		case r.Explicit != "":
			r.Notes = append(r.Notes, fmt.Sprintf(
				"%s still resolves to %q from %s, not to what was just written",
				r.Type, r.Explicit, ownerText(r.ExplicitOwner)))
		default:
			r.Notes = append(r.Notes, fmt.Sprintf("%s has no explicit default after the write", r.Type))
		}
	case intentUnset:
		if r.Explicit != "" {
			r.Notes = append(r.Notes, fmt.Sprintf(
				"unset: %s now inherits %q from %s", r.Type, r.Explicit, ownerText(r.ExplicitOwner)))
		} else {
			r.Notes = append(r.Notes, fmt.Sprintf("unset: %s has no explicit default anywhere", r.Type))
		}
	}
	// A shadow layer that beats our file is reported by the note above, which
	// names the file the value really came from.
}

// planIntent is what a plan meant for the [Default Applications] line of its
// type. "The plan did not touch it" is a third case, not a synonym for
// "removed it": an [Added Associations]-only change must not be reported as
// an unset.
type planIntent uint8

const (
	intentUntouched planIntent = iota
	intentSet
	intentUnset
)

// planTarget is the value the plan intended to leave in [Default Applications]:
// the id it set, or "" with intentUnset when the plan removed the key.
func (p *Plan) planTarget() (string, planIntent) {
	for _, o := range p.Ops {
		if o.Group == SectionDefaults {
			if o.Kind == OpDelete {
				return "", intentUnset
			}
			return o.New, intentSet
		}
	}
	return "", intentUntouched
}

// ownerText keeps a note readable when there is no owner at all.
func ownerText(path string) string {
	if path == "" {
		return "no file"
	}
	return path
}

// String is the one-line summary the status bar prints.
func (r Receipt) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d file(s) written", len(r.Written))
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, ", %d skipped", len(r.Skipped))
	}
	if r.Type != "" {
		fmt.Fprintf(&b, "; %s -> ", r.Type)
		if r.Explicit == "" {
			b.WriteString("no explicit default")
		} else {
			fmt.Fprintf(&b, "%s (explicit, %s)", r.Explicit, ownerText(r.ExplicitOwner))
		}
	}
	return b.String()
}

// ShadowTargets lists the shadow files a plan may want to offer to also write
// (D16). It is the xdg answer re-exposed here so the UI needs one import.
func ShadowTargets(e xdg.Env) []xdg.Shadow {
	return e.ShadowRegistries()
}
