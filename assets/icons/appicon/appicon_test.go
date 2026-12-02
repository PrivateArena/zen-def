package appicon

import (
	"bytes"
	"image"
	_ "image/png"
	"testing"
)

// The size lists are repeated here on purpose: a test that asked the generator
// for its own table would still pass after a stale regeneration, which is the
// only way an embedded raster goes wrong silently. Keep both in step (build.py
// also fails when the rasters on disk disagree with its table).
func TestEmbeddedSizes(t *testing.T) {
	for _, tc := range []struct {
		mark string
		want []int
	}{{App, []int{16, 24, 32, 48, 64, 128}}} {
		got := Sizes(tc.mark)
		if len(got) != len(tc.want) {
			t.Fatalf("Sizes(%q) = %v, want %v (run the icon build script)", tc.mark, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("Sizes(%q)[%d] = %d, want %d", tc.mark, i, got[i], tc.want[i])
			}
		}
	}
}

func TestPNGDecodesAtRequestedSize(t *testing.T) {
	for _, mark := range []string{App} {
		for _, size := range []int{16, 32, 128, 512} {
			raw := PNG(mark, size)
			if raw == nil {
				t.Fatalf("PNG(%q, %d) is empty", mark, size)
			}
			cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("PNG(%q, %d) does not decode: %v", mark, size, err)
			}
			if cfg.Width != cfg.Height {
				t.Errorf("PNG(%q, %d) is %dx%d, want a square", mark, size, cfg.Width, cfg.Height)
			}
		}
	}
}

// Rasters hands the window manager one image per available size.
func TestRastersCoverEverySize(t *testing.T) {
	rasters := Rasters(App)
	if len(rasters) != len(Sizes(App)) {
		t.Fatalf("Rasters returned %d images, want %d", len(rasters), len(Sizes(App)))
	}
	for i, r := range rasters {
		if len(r) == 0 {
			t.Errorf("raster %d is empty", i)
		}
	}
	if Rasters("nope") != nil {
		t.Error("expected no rasters for an unknown mark")
	}
}

func TestPNGOfUnknownMarkIsEmpty(t *testing.T) {
	if PNG("nope", 32) != nil {
		t.Fatal("expected no data for an unknown mark")
	}
}
