package mimeapps

import (
	"bytes"
	"fmt"
	"strings"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// OpKind is what a change does to one line.
type OpKind uint8

const (
	// OpSet writes section/type = value (create or replace).
	OpSet OpKind = iota
	// OpAddList inserts one id at the front of a ";"-list.
	OpAddList
	// OpDelete removes the line.
	OpDelete
)

// String names the operation for the preview.
func (k OpKind) String() string {
	switch k {
	case OpSet:
		return "set"
	case OpAddList:
		return "add"
	case OpDelete:
		return "unset"
	}
	return "change"
}

// Op is one line-level change, kept next to the Write it belongs to so the UI
// can print "which file, which section, old → new" without re-parsing bytes.
type Op struct {
	Path  string
	Group string // section name, e.g. SectionDefaults
	Key   string // the normalised type
	Old   string // the value before ("" when the key did not exist)
	New   string // the value after ("" for a delete)
	Kind  OpKind
}

// Warning codes. The UI prints Msg verbatim; Code lets it group.
const (
	// WarnShadowed: a session shadow file will keep winning after this write
	// (F22). Fixable by re-planning with AlsoWriteShadow.
	WarnShadowed = "SHADOWED"
	// WarnExecMissing: the app we are making the default has an Exec this tool
	// cannot reach, so GLib will quietly pick somebody else (F20).
	WarnExecMissing = "EXEC_MISSING"
	// WarnNotInDB: the type is not in shared-mime-info (x-scheme-handler/*,
	// F9). The caller adds these — mimeapps does not read the MIME database.
	WarnNotInDB = "NOT_IN_DB"
	// WarnTruncatedList: a multi-id default is replaced by one id and the other
	// ids are named (F23: a competitor dropped the ";-chain" silently).
	WarnTruncatedList = "TRUNCATED_LIST"
	// WarnNoFieldCode: the app's Exec cannot receive a URL/file argument. The
	// caller (the wizard) adds these, same reason as NOT_IN_DB.
	WarnNoFieldCode = "NO_FIELD_CODE"
)

// PlanOptions carries the choices the preview shows as checkboxes.
type PlanOptions struct {
	// AddAssoc also puts the new default at the front of [Added Associations],
	// keeping the previous app in the list (F24: GLib's own setter does this).
	AddAssoc bool
	// AlsoWriteShadow patches the session shadow file with the same line
	// (Q6/D16, off by default). It requires a shadow that actually wins.
	AlsoWriteShadow bool
	// RemoveAssoc makes an unset also drop the type from [Added Associations].
	// Off by default: an unset touches nothing the plan did not name.
	RemoveAssoc bool
	// Hints lets the plan warn about a dead Exec (F20) without importing
	// internal/desktop.
	Hints Hints
}

// Plan is the whole change: the bytes, the line-level description of them, the
// things worth warning about, and the fingerprint the writer checks.
//
// A Plan never contains more than the types it was asked about: browsing,
// ticking a checkbox or unchecking a suggested type cannot delete a default the
// user did not set (§5.4, the selectdefaultapplication bug).
type Plan struct {
	Writes   []Write
	Ops      []Op
	Warnings []Warning

	typ   mime.Type
	env   xdg.Env
	hints Hints
}

// Warning is one thing the user should know before or after Apply.
type Warning struct {
	Code    string
	Msg     string
	Fixable bool // this tool has an action that would remove the warning
}

// Type is the type the plan was built for.
func (p *Plan) Type() mime.Type { return p.typ }

// NewPlan assembles writes the caller produced itself into a Plan.
//
// The planners above cover the registry; phase 7's Applications tab also has to
// write a `.desktop`, regenerate `mimeinfo.cache` and patch `helpers.rc` in the
// SAME transaction (§5.4's commitment order). Rather than let internal/ui build
// a []Write and call ApplyAll — which would skip the receipt's "what is in
// force right now" verification — the module offers this constructor: the plan
// keeps the Env and the Hints, so Apply still re-merges and reports the outcome
// (F20, F21, F22) for a multi-file change exactly as for a one-line one.
//
// typ is the type the receipt should verify ("" when the change names no
// single type, e.g. a plain cache rebuild).
func NewPlan(e xdg.Env, h Hints, typ mime.Type, ws []Write, ops ...Op) *Plan {
	return &Plan{Writes: ws, Ops: ops, typ: typ, env: e, hints: h}
}

// AddWarn records a warning the caller found (the plan's own checks cannot see
// the MIME database or the application catalog).
func (p *Plan) AddWarn(w Warning) { p.Warnings = append(p.Warnings, w) }

// IsNoop reports whether applying the plan would change nothing on disk. The
// comparison goes through the document model, so it is a comparison of
// NORMALISED keys and values: "already correct" produces zero writes and an
// untouched file mode (D14: Mimic wrote a guessed default on Apply).
func (p *Plan) IsNoop() bool { return len(p.Writes) == 0 }

// Preview is the human text the dialog shows verbatim: which file, which
// section, old → new, one line per operation.
func (p *Plan) Preview() string {
	if len(p.Ops) == 0 {
		if p.typ != "" {
			return fmt.Sprintf("Nothing to change: %s is already set that way.", p.typ)
		}
		return "Nothing to change."
	}
	var b strings.Builder
	last := ""
	for _, o := range p.Ops {
		if o.Path != last {
			fmt.Fprintf(&b, "%s\n", o.Path)
			last = o.Path
		}
		oldv := o.Old
		if oldv == "" {
			oldv = "(none)"
		}
		newv := o.New
		if o.Kind == OpDelete {
			newv = "(unset)"
		}
		fmt.Fprintf(&b, "  [%s] %s: %s → %s\n", o.Group, o.Key, oldv, newv)
	}
	return strings.TrimRight(b.String(), "\n")
}

// errNoDoc refuses to guess: a plan always works on a document the caller
// loaded, so the write target and its mode are known.
var errNoDoc = fmt.Errorf("mimeapps: nil document")

// checkTarget validates the pieces every planner needs.
func checkTarget(d *Doc, t mime.Type) (mime.Type, error) {
	if d == nil {
		return "", errNoDoc
	}
	if d.Path == "" {
		return "", fmt.Errorf("mimeapps: document has no path to write")
	}
	n := mime.Normalize(t)
	if n == "" || !strings.Contains(string(n), "/") {
		return n, fmt.Errorf("mimeapps: %q is not a MIME type (expected minor/major)", t)
	}
	return n, nil
}

// PlanSetDefault makes id the default for t.
//
// With opts.AddAssoc the id also joins [Added Associations] at the front, and
// the app it replaces stays in the list (F24). With opts.AlsoWriteShadow the
// same line is patched into the session shadow too (D16) — refused when no
// shadow wins, because then the checkbox would be a lie. A plan whose value is
// already there produces zero writes (IsNoop).
func PlanSetDefault(e xdg.Env, d *Doc, t mime.Type, id string, opts PlanOptions) (*Plan, error) {
	n, err := checkTarget(d, t)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("mimeapps: no application id to set for %s", n)
	}

	p := &Plan{typ: n, env: e, hints: opts.Hints}

	old, hadOld := d.Get(SectionDefaults, string(n))
	clone := d.clone()
	clone.Set(SectionDefaults, string(n), id)
	oldAdded, _ := clone.Get(SectionAdded, string(n))
	if opts.AddAssoc {
		clone.AddToList(SectionAdded, string(n), id)
	}

	if !hadOld || !sameDefaultValue(old, id) {
		p.Ops = append(p.Ops, Op{
			Path: d.Path, Group: SectionDefaults, Key: string(n),
			Old: old, New: id, Kind: OpSet,
		})
	}
	if opts.AddAssoc {
		newAdded, _ := clone.Get(SectionAdded, string(n))
		if newAdded != oldAdded {
			p.Ops = append(p.Ops, Op{
				Path: d.Path, Group: SectionAdded, Key: string(n),
				Old: oldAdded, New: newAdded, Kind: OpAddList,
			})
		}
	}
	p.addDocWrites(d, clone)
	if opts.AlsoWriteShadow {
		if err := p.addShadowWrite(e, d, []string{string(n)}, func(c *Doc) { planSetInto(c, n, id, opts.AddAssoc) }); err != nil {
			return nil, err
		}
	}

	// Warnings.
	if hadOld {
		if dropped := droppedIDs(old, id); len(dropped) > 0 {
			p.Warnings = append(p.Warnings, Warning{
				Code: WarnTruncatedList,
				Msg: fmt.Sprintf("replacing the multi-value default %q of %s drops %s",
					old, n, strings.Join(dropped, ", ")),
			})
		}
	}
	if opts.Hints.ExecProblem != nil {
		if why := opts.Hints.ExecProblem(id); why != "" {
			p.Warnings = append(p.Warnings, Warning{
				Code:    WarnExecMissing,
				Msg:     fmt.Sprintf("%s will not really open %s: %s. GLib ignores an entry whose program is unreachable and reports another app instead (F20).", id, n, why),
				Fixable: true,
			})
		}
	}
	p.warnShadow(e, opts)
	return p, nil
}

// Assignment is one "make this id the default for this type" pair.
type Assignment struct {
	Type mime.Type
	ID   string
}

// PlanSetDefaults is PlanSetDefault for several types at once, which is what the
// "Common tasks" strip needs (plan §5.5: one click, one preview, one write per
// file). Planning each type on its own and applying both plans would undo the
// first change, because every Write carries the whole file — that is the same
// class of bug as a competitor's "delete every unchecked type in the app's list"
// (F23), so the module offers the combined form rather than letting the UI
// compose it wrong.
//
// Plan.Type (and therefore Receipt.Explicit) describes the FIRST assignment;
// Ops and Preview() list every line the plan touches.
func PlanSetDefaults(e xdg.Env, d *Doc, items []Assignment, opts PlanOptions) (*Plan, error) {
	if len(items) == 0 {
		return nil, fmt.Errorf("mimeapps: nothing to plan")
	}
	p := &Plan{env: e, hints: opts.Hints}
	clone := d.clone()
	seenID := map[string]bool{}

	for _, it := range items {
		n, err := checkTarget(d, it.Type)
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(it.ID)
		if id == "" {
			return nil, fmt.Errorf("mimeapps: no application id to set for %s", n)
		}
		if p.typ == "" {
			p.typ = n
		}
		old, hadOld := clone.Get(SectionDefaults, string(n))
		clone.Set(SectionDefaults, string(n), id)
		oldAdded, _ := clone.Get(SectionAdded, string(n))
		if opts.AddAssoc {
			clone.AddToList(SectionAdded, string(n), id)
		}
		newAdded, _ := clone.Get(SectionAdded, string(n))
		if !hadOld || !sameDefaultValue(old, id) {
			p.Ops = append(p.Ops, Op{Path: d.Path, Group: SectionDefaults, Key: string(n), Old: old, New: id, Kind: OpSet})
		}
		if opts.AddAssoc && newAdded != oldAdded {
			p.Ops = append(p.Ops, Op{Path: d.Path, Group: SectionAdded, Key: string(n), Old: oldAdded, New: newAdded, Kind: OpAddList})
		}
		if hadOld {
			if dropped := droppedIDs(old, id); len(dropped) > 0 {
				p.Warnings = append(p.Warnings, Warning{
					Code: WarnTruncatedList,
					Msg:  fmt.Sprintf("replacing the multi-value default %q of %s drops %s", old, n, strings.Join(dropped, ", ")),
				})
			}
		}
		if opts.Hints.ExecProblem != nil && !seenID[id] {
			seenID[id] = true
			if why := opts.Hints.ExecProblem(id); why != "" {
				p.Warnings = append(p.Warnings, Warning{
					Code: WarnExecMissing,
					Msg: fmt.Sprintf("%s will not really open %s: %s. GLib ignores an entry whose program is unreachable and reports another app instead (F20).",
						id, n, why),
					Fixable: true,
				})
			}
		}
	}
	p.addDocWrites(d, clone)
	if opts.AlsoWriteShadow {
		keys := make([]string, 0, len(items))
		for _, it := range items {
			keys = append(keys, string(mime.Normalize(it.Type)))
		}
		err := p.addShadowWrite(e, d, keys, func(c *Doc) {
			for _, it := range items {
				planSetInto(c, mime.Normalize(it.Type), strings.TrimSpace(it.ID), opts.AddAssoc)
			}
		})
		if err != nil {
			return nil, err
		}
	}
	p.warnShadow(e, opts)
	return p, nil
}

// PlanUnsetDefault deletes the key from the document's [Default Applications].
// It does not write "!" (that does not clear, F8) and it does not touch any
// other key, any comment or any other section (F23). What becomes effective
// afterwards is the receipt's job, not the plan's (F26: it may inherit from a
// lower layer, and the honest answer is printed after the write).
func PlanUnsetDefault(e xdg.Env, d *Doc, t mime.Type, opts PlanOptions) (*Plan, error) {
	n, err := checkTarget(d, t)
	if err != nil {
		return nil, err
	}
	p := &Plan{typ: n, env: e, hints: opts.Hints}

	old, had := d.Get(SectionDefaults, string(n))
	oldAdded, hadAdded := d.Get(SectionAdded, string(n))
	if !had && !(opts.RemoveAssoc && hadAdded) {
		return p, nil // nothing to remove ⇒ zero writes
	}

	clone := d.clone()
	removed := clone.Delete(SectionDefaults, string(n))
	if opts.RemoveAssoc {
		clone.Delete(SectionAdded, string(n))
	}
	if removed {
		p.Ops = append(p.Ops, Op{
			Path: d.Path, Group: SectionDefaults, Key: string(n),
			Old: old, New: "", Kind: OpDelete,
		})
	}
	if opts.RemoveAssoc && hadAdded {
		newAdded, still := clone.Get(SectionAdded, string(n))
		if !still || newAdded != oldAdded {
			p.Ops = append(p.Ops, Op{
				Path: d.Path, Group: SectionAdded, Key: string(n),
				Old: oldAdded, New: "", Kind: OpDelete,
			})
		}
	}
	p.addDocWrites(d, clone)
	if opts.AlsoWriteShadow {
		if err := p.addShadowWrite(e, d, []string{string(n)}, func(c *Doc) {
			c.Delete(SectionDefaults, string(n))
			if opts.RemoveAssoc {
				c.Delete(SectionAdded, string(n))
			}
		}); err != nil {
			return nil, err
		}
	}
	p.warnShadow(e, opts)
	return p, nil
}

// PlanAddAssociation puts id at the front of [Added Associations] for t without
// touching the default (the "show it in Open With anyway" action).
func PlanAddAssociation(e xdg.Env, d *Doc, t mime.Type, id string, opts PlanOptions) (*Plan, error) {
	n, err := checkTarget(d, t)
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("mimeapps: no application id to add for %s", n)
	}
	p := &Plan{typ: n, env: e, hints: opts.Hints}

	old, _ := d.Get(SectionAdded, string(n))
	clone := d.clone()
	clone.AddToList(SectionAdded, string(n), id)
	newAdded, _ := clone.Get(SectionAdded, string(n))
	if newAdded != old {
		p.Ops = append(p.Ops, Op{
			Path: d.Path, Group: SectionAdded, Key: string(n),
			Old: old, New: newAdded, Kind: OpAddList,
		})
	}
	p.addDocWrites(d, clone)
	p.warnShadow(e, opts)
	return p, nil
}

// planSetInto applies the set (+ optional association) change to another
// document, which is how the shadow file gets the identical patch.
func planSetInto(c *Doc, t mime.Type, id string, addAssoc bool) {
	c.Set(SectionDefaults, string(t), id)
	if addAssoc {
		c.AddToList(SectionAdded, string(t), id)
	}
}

// addDocWrites appends the Write for a modified clone. When the bytes would not
// change, no Write is produced at all: a no-op plan writes zero bytes, keeps the
// mode and keeps the mtime.
func (p *Plan) addDocWrites(d, clone *Doc) {
	p.addWrite(d.Path, d, clone)
}

// addWrite turns one document edit into a Write, skipping the ones that produced
// identical bytes.
func (p *Plan) addWrite(path string, before, after *Doc) {
	if bytes.Equal(before.Encode(), after.Encode()) {
		return
	}
	p.Writes = append(p.Writes, Write{
		Path:     path,
		Bytes:    after.Encode(),
		Mode:     before.Mode,
		BaseHash: before.Hash(),
	})
}

// addShadowWrite patches the session shadow file (D16, Q6) with the same line,
// as one extra Write in the same plan. The mutation is supplied by the caller so
// set and unset share the plumbing; the shadow gets its own Ops, because its old
// value is not the value in our file.
func (p *Plan) addShadowWrite(e xdg.Env, d *Doc, keys []string, mutate func(*Doc)) error {
	sh := winningShadow(e)
	if sh == "" {
		return fmt.Errorf("mimeapps: asked to also write a desktop-specific registry, but no %s shadows mimeapps.list right now (F22)",
			"*-mimeapps.list")
	}
	if sh == d.Path {
		return nil // the caller is already editing the shadow itself
	}
	sd, err := Missing(sh, newFileMode)
	if err != nil {
		return err
	}
	clone := sd.clone()
	type snap struct {
		def, add string
	}
	before := make([]snap, len(keys))
	for i, k := range keys {
		dv, _ := sd.Get(SectionDefaults, k)
		av, _ := sd.Get(SectionAdded, k)
		before[i] = snap{dv, av}
	}
	mutate(clone)
	for i, k := range keys {
		newDefaults, _ := clone.Get(SectionDefaults, k)
		newAdded, _ := clone.Get(SectionAdded, k)
		if before[i].def != newDefaults {
			kind := OpSet
			if newDefaults == "" {
				kind = OpDelete
			}
			p.Ops = append(p.Ops, Op{Path: sh, Group: SectionDefaults, Key: k, Old: before[i].def, New: newDefaults, Kind: kind})
		}
		if before[i].add != newAdded {
			kind := OpAddList
			if newAdded == "" {
				kind = OpDelete
			}
			p.Ops = append(p.Ops, Op{Path: sh, Group: SectionAdded, Key: k, Old: before[i].add, New: newAdded, Kind: kind})
		}
	}
	p.addWrite(sh, sd, clone)
	return nil
}

// winningShadow is the desktop-specific registry that beats the user file for
// BOTH consumers right now (F22). "" when there is none.
func winningShadow(e xdg.Env) string {
	for _, s := range e.ShadowRegistries() {
		if s.Wins && s.Path != "" {
			return s.Path
		}
	}
	return ""
}

// warnShadow says out loud what F22 means for this change: unless we also write
// the shadow, the consumer keeps answering with the shadow's value.
func (p *Plan) warnShadow(e xdg.Env, opts PlanOptions) {
	if opts.AlsoWriteShadow {
		return
	}
	for _, s := range e.ShadowRegistries() {
		if !s.Wins || s.Path == "" {
			continue
		}
		p.Warnings = append(p.Warnings, Warning{
			Code:    WarnShadowed,
			Msg:     s.Why,
			Fixable: true,
		})
		break
	}
}

// sameDefaultValue compares a stored default with a candidate id the way the
// no-op rule requires: normalised, and equal as the whole line.
func sameDefaultValue(raw, id string) bool {
	ids, _, tail := splitList(raw)
	if strings.TrimRight(tail, " \t") != "" {
		return false // trailing junk or a terminator we would remove
	}
	return len(ids) == 1 && ids[0] == id
}

// droppedIDs lists the ids a single-value write removes from a multi-value
// default (F23: the change must be visible, not silent).
func droppedIDs(raw, id string) []string {
	ids, _, _ := splitList(raw)
	var out []string
	for _, s := range ids {
		if s != id {
			out = append(out, s)
		}
	}
	if len(ids) < 2 {
		return nil
	}
	return out
}
