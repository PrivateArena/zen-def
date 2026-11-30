package ui

import (
	"hash/fnv"
	"image"
	"image/color"
	"os"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"zen-def/internal/desktop"
	"zen-def/internal/xdg"

	_ "image/jpeg" // some icons on disk are JPEG
	_ "image/png"  // …and most of them are PNG; both register a decoder
)

// iconCache turns an icon name or an absolute path into pixels, and remembers
// what it decoded. Nothing here decides anything: it resolves what
// Model.IconFor already resolved, and draws a letter when there is no image.
//
// The plan's constraint (D10, F14): PNG in v1, and a theme name that has no
// PNG gets a letter badge — a cosmetic gap, not a wrong answer. The cache is
// capped so a long scroll through 208 entries cannot grow without bound; the
// eviction is insertion-order, which for a list being scrolled is close
// enough to LRU and costs nothing.
type iconCache struct {
	by     map[string]paint.ImageOp
	failed map[string]bool
	order  []string
	// pal is the frame's colour set: the plate behind an icon has to be a
	// different grey in a dark window, and it is decided once per theme here.
	pal pal
	// dens is the frame's rhythm, handed over by layout.go's propagate like
	// the palette: the cap is a density value, so the cache follows the
	// settings file rather than a package-level default.
	dens density
}

// The cache cap is a density value (density.go): the plan's §5.5 "LRU-ish cache
// capped (say 300 images)". Both presets cap it the same today — a tighter
// window does not need a smaller decode cache — but it is ONE number owned by
// the rhythm, so a preset that wants a different cap says it in density.go.

// newIconCache returns an empty cache. Decoding happens on first draw.
func newIconCache() *iconCache {
	return &iconCache{
		by:     map[string]paint.ImageOp{},
		failed: map[string]bool{},
		dens:   defaultDensity(),
	}
}

// image decodes path (PNG or JPEG) into a cached image op. The second result
// is false when there is no readable raster at that path, which is the cue
// for the caller to draw the letter badge instead.
func (c *iconCache) image(path string) (paint.ImageOp, bool) {
	if path == "" {
		return paint.ImageOp{}, false
	}
	if o, ok := c.by[path]; ok {
		return o, true
	}
	if c.failed[path] {
		return paint.ImageOp{}, false
	}
	img, err := decode(path)
	if err != nil {
		c.failed[path] = true
		return paint.ImageOp{}, false
	}
	if len(c.by) >= c.limit() {
		c.evict()
	}
	o := paint.NewImageOp(img)
	c.by[path] = o
	c.order = append(c.order, path)
	return o, true
}

// evict drops the oldest quarter of the cache in one go: fewer map writes
// than one-at-a-time, and the entries it drops are the ones a scrolling user
// has passed.
func (c *iconCache) evict() {
	n := c.limit() / 4
	if n > len(c.order) {
		n = len(c.order)
	}
	for _, p := range c.order[:n] {
		delete(c.by, p)
	}
	c.order = append([]string(nil), c.order[n:]...)
}

// limit is the cap the frame's rhythm asks for: propagate hands this cache the
// same density every widget is drawn with, so the number is read where it is
// spent rather than copied into a field at construction.
func (c *iconCache) limit() int { return c.dens.iconCacheMax }

// decode reads one raster. os.ReadFile is a read: the single-writer gate is
// about mutations, and this package never writes (plan §4).
func decode(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// icon draws the app icon of a desktop id at px×px, or the letter badge.
// id is the .desktop id, which is also the seed of the badge colour, so the
// same app always gets the same colour across a session.
func (c *iconCache) icon(gtx layout.Context, th *material.Theme, m *Model, id string, px int) layout.Dimensions {
	if id == "" {
		// No app to wear: an empty plate. A letter badge for the empty string
		// used to print "?", which read as a bug in the row's data rather
		// than as "nothing is the default here" (phase 6's live-run note).
		return c.emptyBox(gtx, px)
	}
	_, path := m.IconFor(id, px)
	if o, ok := c.image(path); ok {
		return imageBox(gtx, o, px)
	}
	return c.letter(gtx, th, letterFor(id), id, px)
}

// emptyBox is the neutral square for a row with no app behind it.
func (c *iconCache) emptyBox(gtx layout.Context, px int) layout.Dimensions {
	box := image.Pt(px, px)
	st := clip.UniformRRect(image.Rectangle{Max: box}, px/4).Push(gtx.Ops)
	paint.ColorOp{Color: c.pal.card}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: box}
}

// imageBox draws an image scaled into a px×px square.
func imageBox(gtx layout.Context, o paint.ImageOp, px int) layout.Dimensions {
	// An icon that is not square must still not bleed into the next column.
	defer clip.Rect{Max: image.Pt(px, px)}.Push(gtx.Ops).Pop()
	sz := o.Size()
	scale := f32.Point{
		X: float32(px) / float32(max1(sz.X)),
		Y: float32(px) / float32(max1(sz.Y)),
	}
	tr := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, scale)).Push(gtx.Ops)
	o.Add(gtx.Ops)
	// The image op only sets the brush; PaintOp draws it into the current
	// clip (gioui.org/widget.Image.Layout does the same pair).
	paint.PaintOp{}.Add(gtx.Ops)
	tr.Pop()
	return layout.Dimensions{Size: image.Pt(px, px)}
}

func max1(n int) int {
	if n <= 0 {
		return 1
	}
	return n
}

// letterFor is the badge character: the first letter of the de-dasherised id,
// uppercase. "org.kde.kate.desktop" → "O"; a user's "firefox-portable.desktop"
// → "F". It is a fallback label, not a name — the row prints the name anyway.
func letterFor(id string) string {
	s := strings.TrimSuffix(id, desktop.EntrySuffix)
	if s == "" {
		return "?"
	}
	if i := strings.LastIndexAny(s, "/."); i >= 0 && i+1 < len(s) {
		// Prefer the last dotted component: "org.kde.kate" reads as a Kate,
		// not as an "o".
		s = s[i+1:]
	}
	for _, r := range s {
		if r >= 'a' && r <= 'z' {
			return strings.ToUpper(string(r))
		}
		if r >= 'A' && r <= 'Z' {
			return string(r)
		}
	}
	return "?"
}

// letter draws the fallback badge: a rounded square in a colour derived from
// the id, with the letter in it.
func (c *iconCache) letter(gtx layout.Context, th *material.Theme, s, seed string, px int) layout.Dimensions {
	bg := colorFor(seed)
	fg := onColor(bg)
	box := image.Pt(px, px)
	// The badge is exactly px×px. A Flex hands a Rigid child ALL the remaining
	// width, and layout.Center centres inside THAT — the glyph used to land
	// beside its own square while the square, reported as only as wide as the
	// glyph, let the next column start on top of it.
	gtx.Constraints.Min = box
	gtx.Constraints.Max = box

	st := clip.UniformRRect(image.Rectangle{Max: box}, px/4).Push(gtx.Ops)
	paint.ColorOp{Color: bg}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()

	lbl := material.Label(th, unit.Sp(float32(px)*0.5/gtx.Metric.PxPerDp), s)
	lbl.Color = fg
	lbl.Alignment = text.Middle
	dims := layout.Center.Layout(gtx, lbl.Layout)
	dims.Size = box
	return dims
}

// colorFor is the deterministic colour from the id. Two hashes in different
// ranges, so neighbouring letters rarely collide; the saturation is fixed and
// the lightness kept mid-to-dark so white text always reads.
func colorFor(id string) color.NRGBA {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	v := h.Sum32()
	hue := float64(v%360) / 360.0
	r, g, b := hsl(hue, 0.45, 0.42)
	return color.NRGBA{R: uint8(r * 255), G: uint8(g * 255), B: uint8(b * 255), A: 255}
}

// onColor picks black or white text for a badge of the given background. The
// darkness rule itself — threshold and weights — is owned by xdg.IsDarkRGB
// (theme.go), the same question the KDE colour table asks; this only paints.
func onColor(bg color.NRGBA) color.NRGBA {
	if xdg.IsDarkRGB(bg.R, bg.G, bg.B) {
		return color.NRGBA{0xff, 0xff, 0xff, 0xff}
	}
	return color.NRGBA{0x20, 0x20, 0x20, 0xff}
}

// hsl is the tiny converter the badge needs; pulling in a package for three
// lines of arithmetic would be a worse dependency than the arithmetic.
func hsl(h, s, l float64) (float64, float64, float64) {
	c := (1 - abs(2*l-1)) * s
	x := c * (1 - abs(mod(h*2, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 1.0/6.0:
		r, g, b = c, x, 0
	case h < 2.0/6.0:
		r, g, b = x, c, 0
	case h < 3.0/6.0:
		r, g, b = 0, c, x
	case h < 4.0/6.0:
		r, g, b = 0, x, c
	case h < 5.0/6.0:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	return r + m, g + m, b + m
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

func mod(a, b float64) float64 {
	return a - b*float64(int(a/b))
}
