package wmicon

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func encode(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode: %v", err)
	}
	return buf.Bytes()
}

// solid builds a size x size PNG filled with c.
func solid(t *testing.T, size int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, c)
		}
	}
	return encode(t, img)
}

const (
	opaqueRed   = 0xffff0000
	transparent = 0x00000000
)

func TestCardsLayout(t *testing.T) {
	cards, err := Cards([][]byte{
		solid(t, 1, color.NRGBA{R: 0xff, A: 0xff}),
		solid(t, 2, color.NRGBA{}),
	})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	want := []uint32{
		1, 1, opaqueRed,
		2, 2, transparent, transparent, transparent, transparent,
	}
	if len(cards) != len(want) {
		t.Fatalf("len(cards) = %d, want %d (%v)", len(cards), len(want), cards)
	}
	for i := range want {
		if cards[i] != want[i] {
			t.Errorf("cards[%d] = %#08x, want %#08x", i, cards[i], want[i])
		}
	}
}

// A panel gets one property carrying every size, each preceded by its
// dimensions; a broken header makes the window manager skip the whole set.
func TestCardsKeepsEverySize(t *testing.T) {
	sizes := []int{16, 24, 32}
	var rasters [][]byte
	for _, s := range sizes {
		rasters = append(rasters, solid(t, s, color.NRGBA{R: 1, G: 2, B: 3, A: 4}))
	}
	cards, err := Cards(rasters)
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	pos := 0
	for _, s := range sizes {
		if cards[pos] != uint32(s) || cards[pos+1] != uint32(s) {
			t.Fatalf("icon at word %d has header %dx%d, want %dx%d", pos, cards[pos], cards[pos+1], s, s)
		}
		pos += 2 + s*s
	}
	if pos != len(cards) {
		t.Errorf("payload is %d words, headers account for %d", len(cards), pos)
	}
}

// Palette and truecolour PNGs decode to image types other than NRGBA and take
// the generic pixel path; the payload has to come out the same either way.
func TestCardsOtherColourModels(t *testing.T) {
	palette := color.Palette{color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0x44}}
	indexed := image.NewPaletted(image.Rect(0, 0, 1, 1), palette)
	indexed.SetColorIndex(0, 0, 0)

	rgb := image.NewRGBA(image.Rect(0, 0, 1, 1))
	rgb.Set(0, 0, color.RGBA{B: 0xff, A: 0xff})

	cards, err := Cards([][]byte{encode(t, indexed), encode(t, rgb)})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if got, want := cards[2], uint32(0x44112233); got != want {
		t.Errorf("paletted pixel = %#08x, want %#08x (straight alpha, not premultiplied)", got, want)
	}
	if got, want := cards[5], uint32(0xff0000ff); got != want {
		t.Errorf("rgb pixel = %#08x, want %#08x", got, want)
	}
}

func TestCardsRejectsGarbage(t *testing.T) {
	if _, err := Cards([][]byte{{'P', 'N', 'G', 0, 1, 2}}); err == nil {
		t.Fatal("expected an error for a truncated PNG")
	}
}

// A window of 0 means the toolkit has no X11 window - Wayland, Windows, macOS -
// and costs the caller nothing, because nothing is decoded before the refusal.
func TestSetNeedsWindow(t *testing.T) {
	if err := Set(0, [][]byte{solid(t, 1, color.NRGBA{A: 0xff})}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Set with no window = %v, want ErrUnsupported", err)
	}
}

func TestSetNeedsData(t *testing.T) {
	if err := Set(1, nil); err == nil {
		t.Fatal("expected an error when no icon data is given")
	}
}

// An oversized raster is dropped, not published: it is a generation mistake, and
// it must not leave the window iconless. Every published side stays legal.
func TestCardsDropsOversized(t *testing.T) {
	cards, err := Cards([][]byte{
		solid(t, 32, color.NRGBA{R: 1, A: 0xff}),
		solid(t, MaxEdge+1, color.NRGBA{G: 1, A: 0xff}),
	})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if len(cards) != 2+32*32 {
		t.Errorf("payload is %d words, want the 32 px card only", len(cards))
	}
}

// Nothing usable left means nothing to publish, and that has to be reported
// rather than writing an empty property over the icon.
func TestCardsNeedsUsableRaster(t *testing.T) {
	if _, err := Cards([][]byte{solid(t, MaxEdge*2, color.NRGBA{A: 0xff})}); !errors.Is(err, ErrNoRaster) {
		t.Fatalf("Cards with one oversized raster = %v, want ErrNoRaster", err)
	}
}

// The property stays one X request: past the budget the remaining sizes are left
// out instead of the whole publication failing.
func TestCardsStaysWithinBudget(t *testing.T) {
	var rasters [][]byte
	for i := 0; i < 20; i++ {
		rasters = append(rasters, solid(t, MaxEdge, color.NRGBA{B: byte(i), A: 0xff}))
	}
	cards, err := Cards(rasters)
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if len(cards) > MaxWords {
		t.Errorf("payload is %d words, over the %d word budget", len(cards), MaxWords)
	}
}
