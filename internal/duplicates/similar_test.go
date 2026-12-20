package duplicates

import (
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"cleanpulse/internal/config"
)

func makePatternImage(w, h int, invert bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8((x * 255 / w) ^ (y * 127 / h))
			if invert {
				v = 255 - v
			}
			img.Set(x, y, color.RGBA{R: v, G: uint8(y * 255 / h), B: uint8(x * 255 / w), A: 255})
		}
	}
	return img
}

func savePNG(t *testing.T, p string, img image.Image) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func saveJPG(t *testing.T, p string, img image.Image) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
}

func TestScanSimilarAndThumbnailAndGuard(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "orig.png")
	resized := filepath.Join(dir, "resized.jpg")
	diffImg := filepath.Join(dir, "different.png")

	savePNG(t, orig, makePatternImage(400, 300, false))
	saveJPG(t, resized, makePatternImage(200, 150, false))
	savePNG(t, diffImg, makePatternImage(300, 300, true))

	cfg := config.DefaultConfig()
	res, err := ScanSimilar(context.Background(), []string{dir}, 6, cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.TotalGroups != 1 || len(res.Groups[0].Photos) != 2 {
		t.Fatalf("expected 1 similar group with 2 photos, got %+v", res)
	}
	if res.Groups[0].Photos[0].Name != "orig.png" || !res.Groups[0].Photos[0].BestQuality {
		t.Fatalf("expected orig.png (higher res) marked BestQuality, got %+v", res.Groups[0].Photos)
	}

	// Keep-at-least-1 guard must block deleting both
	if _, err := DeleteSimilar(res.Groups, []string{orig, resized}, "permanent", 1, cfg, `C:\App`, `C:\Data`); err == nil {
		t.Fatalf("expected DeleteSimilar keep-one safeguard error")
	}

	// Thumbnail renders valid JPEG magic header (FF D8)
	thumb, err := RenderThumbnailJPEG(orig, 120)
	if err != nil || len(thumb) < 100 || thumb[0] != 0xFF || thumb[1] != 0xD8 {
		t.Fatalf("invalid JPEG thumbnail: err=%v len=%d", err, len(thumb))
	}
}
