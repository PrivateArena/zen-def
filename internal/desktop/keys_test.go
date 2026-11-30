package desktop

// keys_test.go guards the one owner of the .desktop key vocabulary: the order
// RenderEntry produces IS specKeys' Order column, the editor's field set IS
// specKeys' Edited column, and a key the table has never heard of must still
// survive parse → render → parse unchanged (F34's "nothing is lost", which no
// amount of modelling may regress).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zen-def/internal/mime"
	"zen-def/internal/xdg"
)

// pinnedKeyOrder is the emission order the renderer has produced since phase
// 4b. The TABLE must encode the existing order, never the other way round, so
// this is the test that says so.
var pinnedKeyOrder = []string{
	"Type", "Name", "GenericName", "Comment", "Icon", "Exec",
	"TryExec", "Path", "StartupNotify",
	"Terminal", "NoDisplay", "Hidden",
	"MimeType", "Categories", "Keywords",
}

func TestKeyOrderIsTheRenderedOrder(t *testing.T) {
	got := KeyOrder()
	if strings.Join(got, ",") != strings.Join(pinnedKeyOrder, ",") {
		t.Fatalf("KeyOrder() = %v, want the order RenderEntry has always emitted: %v", got, pinnedKeyOrder)
	}

	// And the renderer really follows it: an entry that carries EVERY ordered
	// key plus a few unordered ones must come out in exactly that order.
	en := Entry{
		ID:   "order.desktop",
		Name: "N", GenericName: "G", Comment: "C", Icon: "i", Exec: "/bin/x",
		Mimes:      []mime.Type{"text/plain"},
		Categories: []string{"Utility"},
		Keys:       map[string]string{},
	}
	for _, k := range pinnedKeyOrder {
		en.Keys[k] = ""
	}
	en.Keys["Type"] = TypeApplication
	en.Keys["Name"] = "N"
	en.Keys["GenericName"] = "G"
	en.Keys["Comment"] = "C"
	en.Keys["Icon"] = "i"
	en.Keys["Exec"] = "/bin/x"
	en.Keys["TryExec"] = "/bin/x"
	en.Keys["Path"] = "/bin"
	en.Keys["StartupNotify"] = "true"
	en.Keys["Terminal"] = "false"
	en.Keys["NoDisplay"] = "false"
	en.Keys["Hidden"] = "false"
	en.Keys["MimeType"] = "text/plain;"
	en.Keys["Categories"] = "Utility;"
	en.Keys["Keywords"] = "a;b;"
	// Two unordered keys: they belong in the sorted remainder, after the block.
	en.Keys["X-Zzz"] = "1"
	en.Keys["Actions"] = "Open;"

	// The Keywords/Type rows the struct does not back must be reachable: the
	// renderer reads them out of Keys, so drop the struct fields it prefers.
	en.Type = ""
	out, err := RenderEntry(en)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		names = append(names, strings.SplitN(line, "=", 2)[0])
	}
	// The leading block is the table's order, then the sorted remainder.
	want := append([]string{}, pinnedKeyOrder...)
	want = append(want, "Actions", "X-Zzz")
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("rendered key order = %v, want %v\nbytes:\n%s", names, want, out)
	}
}

func TestKeyOrderHasNoGapsOrDupes(t *testing.T) {
	seen := map[string]bool{}
	orders := map[int]string{}
	for _, s := range specKeys {
		if seen[s.Name] {
			t.Errorf("specKeys names %q twice; the table has one row per key", s.Name)
		}
		seen[s.Name] = true
		if s.Order == 0 {
			continue
		}
		if who, dup := orders[s.Order]; dup {
			t.Errorf("specKeys: %q and %q both claim Order %d, so the render order is a coin flip", who, s.Name, s.Order)
		}
		orders[s.Order] = s.Name
	}
	for i := 1; i <= len(orders); i++ {
		if _, ok := orders[i]; !ok {
			t.Errorf("specKeys: no key has Order %d, so KeyOrder() would silently drop one", i)
		}
	}
}

// TestEveryEditedKeyIsModelled is task (a): the editor's promise (Edited) may
// only name a key the table also types AND orders, because render.go writes an
// edited key out of the struct at its Order position.
func TestEveryEditedKeyIsModelled(t *testing.T) {
	for _, name := range EditedKeys() {
		s, ok := KeySpecOf(name)
		if !ok {
			t.Errorf("EditedKeys() names %q, which is not a row of specKeys", name)
			continue
		}
		if s.Order == 0 {
			t.Errorf("edited key %q has no Order, so RenderEntry would write it twice", name)
		}
		if !IsEdited(name) {
			t.Errorf("IsEdited(%q) = false for a key in EditedKeys()", name)
		}
	}
	// A locale variant is not the field it derives from: the form edits the
	// untranslated value and the variant is carried over, so it is KEPT.
	if IsEdited("Name[de]") {
		t.Error("IsEdited(\"Name[de]\") = true; a variant has no field of its own")
	}
	// The keys the audit found missing from every list are modelled now.
	for _, name := range []string{"TryExec", "D-BusActivator", "DBusActivator", "StartupWMClass"} {
		if _, ok := KeySpecOf(name); !ok {
			t.Errorf("%q is in no row of specKeys", name)
		}
	}
	if kindOf("D-BusActivator") != vBool {
		t.Error("D-BusActivator is a boolean per the desktop-entry spec")
	}
	if kindOf("TryExec") != vString || kindOf("StartupWMClass") != vString {
		t.Error("TryExec and StartupWMClass are string values")
	}
}

// TestUnmodelledKeyRoundTrips is task (b): a key the table does not name must
// still survive parse → render → parse, and the second render must be a fixed
// point (byte-stable), which is what F34 promises for keys zen-def has no idea
// about.
func TestUnmodelledKeyRoundTrips(t *testing.T) {
	const src = "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=Odd\n" +
		"Exec=/bin/odd %F\n" +
		"MimeType=text/plain;\n" +
		"X-Some-Future-Key=a b c\n" +
		"PrefersNonDefaultGPU=true\n" +
		"X-KDE-HasNativeWindows=false\n"
	dir := t.TempDir()
	p := filepath.Join(dir, "odd.desktop")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	en, err := ReadEntry(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"X-Some-Future-Key", "PrefersNonDefaultGPU", "X-KDE-HasNativeWindows"} {
		if _, ok := specKeysByName[k]; ok {
			t.Fatalf("%q is now in the table, so this test no longer proves anything", k)
		}
		if _, ok := en.Keys[k]; !ok {
			t.Fatalf("parse lost %q: %v", k, en.Keys)
		}
	}
	r1, err := RenderEntry(en)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"X-Some-Future-Key=a b c", "PrefersNonDefaultGPU=true", "X-KDE-HasNativeWindows=false"} {
		if !strings.Contains(string(r1), k) {
			t.Errorf("render lost %q:\n%s", k, r1)
		}
	}
	back, err := ReadEntryIn(xdg.Load(), write(t, dir, "odd.desktop", r1))
	if err != nil {
		t.Fatal(err)
	}
	if diffs := keySetDiff(en, back); len(diffs) != 0 {
		t.Errorf("parse→render→parse changed keys: %v", diffs)
	}
	r2, err := RenderEntry(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(r1) != string(r2) {
		t.Errorf("second render is not a fixed point:\nfirst:\n%s\nsecond:\n%s", r1, r2)
	}
}

// write puts one file in dir and returns its path.
func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(dir, "rt-"+name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestStrayKeysKeepTheirPlace models the three keys folded into the table
// without an Order: they must land in the sorted remainder exactly where the
// byte-sort put them before, so no existing file's bytes move.
func TestStrayKeysKeepTheirPlace(t *testing.T) {
	p := filepath.Join(repoRoot(t), "testdata", "apps", "home", "user", ".local", "share", "applications", "ai.storyteller.photocraft.desktop")
	en, err := ReadEntry(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := en.Keys["StartupWMClass"]; !ok {
		t.Skip("the fixture entry no longer carries StartupWMClass")
	}
	out, err := RenderEntry(en)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(out), "\n")
	at := func(key string) int {
		for i, l := range lines {
			if strings.HasPrefix(l, key+"=") {
				return i
			}
		}
		return -1
	}
	// StartupWMClass sorts after Categories/Keywords-style block entries and
	// before the X- vendor keys: the sorted remainder, unchanged.
	if i := at("StartupWMClass"); i < 0 {
		t.Fatalf("StartupWMClass vanished:\n%s", out)
	} else if k := at("Keywords"); k >= 0 && i < k {
		t.Errorf("StartupWMClass moved above the ordered block:\n%s", out)
	} else if x := at("X-AppImage-Integrate"); x >= 0 && i > x {
		t.Errorf("StartupWMClass moved out of the sorted remainder:\n%s", out)
	}
}

// TestXfceHelperKeyTableIsTheRenderedFile guards the other half of the same
// promise: xfceHelperKeys is the file, so the table cannot drift from the bytes
// the golden pins (testdata/reference-xfce-helper.desktop).
func TestXfceHelperKeyTableIsTheRenderedFile(t *testing.T) {
	out, err := RenderXfceHelper(xdg.Load(), "MailReader", XfceHelperName("MailReader")+EntrySuffix,
		"/bin/app %u", "/bin/app", "app", "app")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" || strings.HasPrefix(line, "[") {
			continue
		}
		keys = append(keys, strings.SplitN(line, "=", 2)[0])
	}
	if strings.Join(keys, ",") != strings.Join(xfceHelperKeys, ",") {
		t.Errorf("rendered keys = %v, want the table %v", keys, xfceHelperKeys)
	}
	// The name the ui writes into helpers.rc is the file's stem, spelled once.
	if XfceHelperName("WebBrowser") != "custom-WebBrowser" {
		t.Errorf("XfceHelperName(WebBrowser) = %q", XfceHelperName("WebBrowser"))
	}
	if got := XfceHelperName("WebBrowser") + EntrySuffix; got != "custom-WebBrowser.desktop" {
		t.Errorf("helper id = %q", got)
	}
}
