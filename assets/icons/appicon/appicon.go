// Package appicon carries the application artwork inside the binary, so the
// window manager, the tray and the about screen can use it before any file has
// been installed. The PNGs are generated: edit the geometry in build.py and
// rerun it. A mark with no raster behind it is a build error: //go:embed
// refuses a pattern that matches no file, so delete both the const and its glob
// when the app carries only one mark.
package appicon

import (
	"embed"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
)

// The glob is per mark on purpose: a loose "*-*.png" would embed any stray raster
// that happened to be generated next to these, changing the payload of every
// consumer without a word in the diff. zen-def has one mark, so this names one
// glob; build.py's MARKS table is the other copy of that answer.
//
//go:embed app-*.png
var files embed.FS

// App is the mark build.py emits, named to match its MARKS table: the taskbar,
// launcher and window-manager face of the application.
const App = "app"

// Sizes lists the pixel sizes embedded for a mark, smallest first.
func Sizes(mark string) []int {
	names, err := fs.Glob(files, mark+"-*.png")
	if err != nil {
		return nil
	}
	var out []int
	for _, n := range names {
		size, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(path.Base(n), mark+"-"), ".png"))
		if err != nil {
			continue
		}
		out = append(out, size)
	}
	sort.Ints(out)
	return out
}

// PNG returns the embedded raster of a mark at the closest available size.
func PNG(mark string, size int) []byte {
	available := Sizes(mark)
	if len(available) == 0 {
		return nil
	}
	best := available[0]
	for _, s := range available {
		if abs(s-size) < abs(best-size) {
			best = s
		}
	}
	data, err := files.ReadFile(mark + "-" + strconv.Itoa(best) + ".png")
	if err != nil {
		return nil
	}
	return data
}

// Rasters returns every embedded size of a mark, smallest first, for consumers
// that pick the best fit themselves, such as the X11 _NET_WM_ICON property.
func Rasters(mark string) [][]byte {
	var out [][]byte
	for _, s := range Sizes(mark) {
		if data := PNG(mark, s); data != nil {
			out = append(out, data)
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
