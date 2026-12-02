package desktop

// keys.go is the ONE owner of the .desktop key vocabulary. Every fact about a
// standard key lives in specKeys below and nowhere else:
//
//   - its value kind, which decides unescaping on the way in (entry.go) and
//     whether the way out escapes again (render.go);
//   - its emission order, which is the order RenderEntry writes the leading
//     block of [Desktop Entry] in (Order 0 = "no place in the leading block":
//     the key is re-emitted with the sorted remainder, exactly where it
//     always went);
//   - whether the entry editor has a FIELD for it (Edited), which is what the
//     ui asks to decide what counts as "kept untouched".
//
// Before this file the same list was typed four times — specKinds in
// entry.go, a switch in readEntry, a hand-written emission order plus the
// literal {"TryExec","Path","StartupNotify"} group in render.go, and the ui's
// own list of edited keys — and they had already drifted (TryExec existed only
// in render.go, D-BusActivator/DBusActivator/StartupWMClass in nowhere at all,
// and the ui list made the editor under-report what it preserved).
//
// Adding a key therefore means adding one row here; parse, render and the
// editor follow.

// KeySpec is one row of the key vocabulary.
type KeySpec struct {
	// Name is the key token as the spec spells it, without a locale tag.
	Name string
	// Kind is the value type: it decides unescaping on read and escaping on
	// write (unknown and X- keys are strings, the spec's rule for vendor keys).
	Kind valueKind
	// Order is the position in RenderEntry's leading block, 1 first. 0 means
	// "not in the leading block": the key is re-emitted with the sorted
	// remainder, which is where every key that was never ordered went.
	Order int
	// Edited says the structured entry editor has a field for this key, so the
	// ui must NOT list it under "kept untouched". A locale variant (Name[de])
	// is not the field: it is carried over verbatim, so it is kept.
	Edited bool
}

// specKeys is the vocabulary. The Order values ARE the emission order the
// renderer has always produced (Type, Name, GenericName, Comment, Icon, Exec,
// TryExec, Path, StartupNotify, Terminal, NoDisplay, Hidden, MimeType,
// Categories, Keywords); keys the spec knows but the renderer never ordered
// (Actions, NotShowIn, Version, the KDE numerics, …) carry Order 0 and stay in
// the sorted remainder, so no existing file's bytes move.
var specKeys = []KeySpec{
	// The leading block, in the renderer's order.
	{Name: "Type", Kind: vString, Order: 1},
	{Name: "Name", Kind: vLocale, Order: 2, Edited: true},
	{Name: "GenericName", Kind: vLocale, Order: 3},
	// Comment is the sentence a menu prints under the name, so the entry form
	// has a field for it: an entry registered here must not have to be fixed up
	// in a text editor to say what it is.
	{Name: "Comment", Kind: vLocale, Order: 4, Edited: true},
	{Name: "Icon", Kind: vString, Order: 5, Edited: true},
	{Name: "Exec", Kind: vString, Order: 6, Edited: true},
	// TryExec, Path and StartupNotify are never invented: §5.3 says they are
	// emitted only when the source entry had them, which is render.go's
	// fall-through rule for an ordered key with no struct field.
	{Name: "TryExec", Kind: vString, Order: 7},
	{Name: "Path", Kind: vString, Order: 8},
	{Name: "StartupNotify", Kind: vBool, Order: 9},
	{Name: "Terminal", Kind: vBool, Order: 10, Edited: true},
	{Name: "NoDisplay", Kind: vBool, Order: 11, Edited: true},
	{Name: "Hidden", Kind: vBool, Order: 12, Edited: true},
	{Name: "MimeType", Kind: vList, Order: 13, Edited: true},
	{Name: "Categories", Kind: vList, Order: 14, Edited: true},
	{Name: "Keywords", Kind: vList, Order: 15},

	// Keys the spec types but this renderer never ordered: sorted remainder,
	// correct kind.
	{Name: "Actions", Kind: vString},
	{Name: "NotShowIn", Kind: vList},
	{Name: "OnlyShowIn", Kind: vList},
	{Name: "Implements", Kind: vList},
	{Name: "Version", Kind: vNumeric},
	{Name: "InitialPreference", Kind: vNumeric},
	// The three that lived in no list at all before (they are in real files:
	// testdata's photocraft.desktop ships StartupWMClass).
	{Name: "D-BusActivator", Kind: vBool},
	// The older spelling of the same key, still written by some entries.
	{Name: "DBusActivator", Kind: vBool},
	{Name: "StartupWMClass", Kind: vString},
	// KDE extensions, numeric in practice.
	{Name: "MaxWidth", Kind: vNumeric},
	{Name: "Opacity", Kind: vNumeric},
}

// specKeysByName indexes specKeys by exact key token.
var specKeysByName = func() map[string]KeySpec {
	m := make(map[string]KeySpec, len(specKeys))
	for _, s := range specKeys {
		m[s.Name] = s
	}
	return m
}()

// KeyKind is the value kind of one key token: vString for anything the table
// does not name, which is the spec's rule for unknown and vendor keys.
func KeyKind(name string) valueKind {
	if s, ok := specKeysByName[name]; ok {
		return s.Kind
	}
	return vString
}

// KeySpecOf is one row of the vocabulary and whether the table knows it.
func KeySpecOf(name string) (KeySpec, bool) {
	s, ok := specKeysByName[name]
	return s, ok
}

// kindOf is the parser's and renderer's own view of KeyKind: the value kind of
// one key token (the caller passes the base name, locale tag already split
// off).
func kindOf(key string) valueKind { return KeyKind(key) }

// KeyOrder is the renderer's leading block: the keys with an Order, in that
// order. It is the only answer to "in which order does RenderEntry write".
func KeyOrder() []string {
	n := 0
	for _, s := range specKeys {
		if s.Order > 0 {
			n++
		}
	}
	out := make([]string, 0, n)
	for order := 1; order <= n; order++ {
		for _, s := range specKeys {
			if s.Order == order {
				out = append(out, s.Name)
			}
		}
	}
	return out
}

// EditedKeys is the structured editor's field set: every key the form writes,
// so nothing else may be described as edited and nothing edited may be
// described as kept.
func EditedKeys() []string {
	var out []string
	for _, s := range specKeys {
		if s.Edited {
			out = append(out, s.Name)
		}
	}
	return out
}

// IsEdited reports whether the entry editor has a field for exactly this key.
// A locale-tagged variant is never the field it derives from: the form edits
// the untranslated value and the variants are carried over, so they are kept.
func IsEdited(key string) bool {
	s, ok := specKeysByName[key]
	return ok && s.Edited
}
