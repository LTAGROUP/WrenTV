package images

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func TestSquareIcon(t *testing.T) {
	for _, c := range []struct {
		logo, bg color.RGBA
	}{
		{color.RGBA{200, 20, 30, 255}, color.RGBA{255, 255, 255, 255}},
		{color.RGBA{255, 255, 255, 255}, color.RGBA{0x17, 0x15, 0x1c, 255}},
	} {
		src := image.NewRGBA(image.Rect(0, 0, 500, 100))
		draw.Draw(src, src.Bounds(), image.NewUniform(c.logo), image.Point{}, draw.Src)
		out := squareIcon(src)
		if out.Bounds().Dx() != iconSize || out.Bounds().Dy() != iconSize {
			t.Fatalf("size %v", out.Bounds())
		}
		if got := out.RGBAAt(5, 5); got != c.bg {
			t.Errorf("background %v, want %v", got, c.bg)
		}
		if got := out.RGBAAt(iconSize/2, iconSize/2); got != c.logo {
			t.Errorf("middle %v, want %v", got, c.logo)
		}
	}
}

func TestIconPath(t *testing.T) {
	for in, want := range map[string]string{"": "", "/aBc1.png": "/icon-aBc1.png", "/aBc1.svg": "/icon-aBc1.png"} {
		got := IconPath(in)
		if got != want || (got != "" && !validPath.MatchString(got)) {
			t.Errorf("IconPath(%q) = %q", in, got)
		}
	}
}
