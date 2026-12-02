// Package wmicon publishes the application icon to the window manager.
//
// A Gio window carries its class but no icon: on X11 nothing is ever written to
// _NET_WM_ICON, the property a panel reads to draw a taskbar button, so the icon
// can only come from an installed desktop entry. Writing it from inside the
// process makes the binary carry its own face.
//
// The window id comes from the toolkit - Gio reports it in an X11ViewEvent as
// soon as the window exists - so nothing has to be hunted for: no window
// enumeration, no class matching, no waiting for a map. Wayland has no icon
// property a client may set, and there the toolkit reports a WaylandViewEvent
// instead, so Set is handed a zero window and answers ErrUnsupported; the shell
// resolves the icon from the app_id and the desktop entry.
//
// Windows and macOS have no runtime call either: their icons are build artifacts,
// the .syso resource that Gio loads by id 1 for its window class and the .icns
// inside the app bundle. See assets/icons.
package wmicon

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
)

// ErrUnsupported means the platform has no icon property a client may set.
var ErrUnsupported = errors.New("wmicon: window manager publishes no icon property")

// ErrNoDisplay means no window manager could be reached.
var ErrNoDisplay = errors.New("wmicon: cannot open the X server")

// ErrNoRaster means every raster handed over was unusable.
var ErrNoRaster = errors.New("wmicon: no icon raster within the published size range")

const (
	// MaxEdge is the largest icon side published. Panels scale down freely, so a
	// bigger raster buys nothing on the window manager side of the fence while
	// making every reader decode it, and belongs in the desktop entry instead.
	MaxEdge = 256
	// MaxWords bounds the payload to 512 KiB, one X protocol request: the
	// embedded set reaches 128 px and stays well under it.
	MaxWords = 1 << 17
)

// Supported reports whether this build can publish an icon at all. Callers use
// it to skip the work; Set answers the same question with ErrUnsupported.
func Supported() bool { return supported }

// Set writes the icon onto the window the toolkit reported. window is the X11 id
// from a Gio view event; zero means there is no X11 window - Wayland, Windows,
// macOS - and is refused before a single pixel is decoded. rasters are PNGs of
// the same mark at different sizes, so the panel can pick the one it needs
// instead of scaling one of them.
func Set(window uintptr, rasters [][]byte) error {
	if !supported || window == 0 {
		return ErrUnsupported
	}
	if len(rasters) == 0 {
		return errors.New("wmicon: no icon data")
	}
	cards, err := Cards(rasters)
	if err != nil {
		return err
	}
	return publish(window, cards)
}

// Cards packs the rasters into the payload of _NET_WM_ICON: for every image its
// width, its height, then width*height pixels as 0xAARRGGBB. Kept apart from the
// X11 call so the layout can be tested anywhere. Rasters outside 1..MaxEdge on a
// side are dropped rather than published; an oversized icon is a generation
// mistake, not a reason to leave the window without one.
func Cards(rasters [][]byte) ([]uint32, error) {
	var cards []uint32
	for i, raw := range rasters {
		src, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("wmicon: raster %d: %w", i, err)
		}
		img := toNRGBA(src)
		b := img.Bounds()
		pixels := b.Dx() * b.Dy()
		if pixels <= 0 || b.Dx() > MaxEdge || b.Dy() > MaxEdge {
			continue
		}
		if len(cards)+2+pixels > MaxWords {
			break
		}
		cards = append(cards, uint32(b.Dx()), uint32(b.Dy()))
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				off := img.PixOffset(x, y)
				cards = append(cards, uint32(img.Pix[off+3])<<24|
					uint32(img.Pix[off])<<16|uint32(img.Pix[off+1])<<8|uint32(img.Pix[off+2]))
			}
		}
	}
	if len(cards) == 0 {
		return nil, ErrNoRaster
	}
	return cards, nil
}

// toNRGBA re-expresses a decoded image as straight, 8 bit alpha. Reading pixels
// back through At() would return them premultiplied, and undoing that loses a
// bit per channel.
func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}
