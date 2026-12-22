package images

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg" // logos are PNGs, but nothing promises it
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// TV channel logos come in any shape, mostly wide, while the apps' service
// tiles show a square icon and crop to it. So a channel's logo is served
// centered on a square of its own, under its name with this in front.
const iconPrefix = "/icon-"

const (
	iconSize   = 300
	iconWidth  = 236 // the most a logo takes up of the icon
	iconHeight = 190
)

// IconPath is where a TMDB logo is served as a square icon.
func IconPath(logo string) string {
	name := strings.TrimPrefix(logo, "/")
	if name == "" {
		return ""
	}
	// TMDB serves its SVG logos as PNGs too.
	return iconPrefix + strings.TrimSuffix(strings.TrimSuffix(name, ".svg"), ".png") + ".png"
}

func (c *Cache) makeIcon(logo, dst string) error {
	resp, err := c.client.Get(imageBase + "w500" + logo)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("logo %s: %s", logo, resp.Status)
	}
	src, _, err := image.Decode(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, squareIcon(src)); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".part"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

// squareIcon centers a logo on white, or on near-black when the logo itself
// is mostly white.
func squareIcon(src image.Image) *image.RGBA {
	b := src.Bounds()
	w, h := iconWidth, max(1, b.Dy()*iconWidth/max(1, b.Dx()))
	if h > iconHeight {
		w, h = max(1, b.Dx()*iconHeight/max(1, b.Dy())), iconHeight
	}
	logo := shrink(src, w, h)

	var light, seen float64
	for i := 0; i < len(logo.Pix); i += 4 {
		a := float64(logo.Pix[i+3])
		// Premultiplied, so this is already weighted by how opaque it is.
		light += 0.299*float64(logo.Pix[i]) + 0.587*float64(logo.Pix[i+1]) + 0.114*float64(logo.Pix[i+2])
		seen += a
	}
	bg := color.RGBA{255, 255, 255, 255}
	if seen > 0 && light/seen > 0.8 {
		bg = color.RGBA{0x17, 0x15, 0x1c, 255}
	}
	out := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	draw.Draw(out, out.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	x, y := (iconSize-w)/2, (iconSize-h)/2
	draw.Draw(out, image.Rect(x, y, x+w, y+h), logo, image.Point{}, draw.Over)
	return out
}

// shrink resizes by averaging the source pixels under each new one.
func shrink(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0 := b.Min.Y + y*b.Dy()/h
		y1 := max(y0+1, b.Min.Y+(y+1)*b.Dy()/h)
		for x := range w {
			x0 := b.Min.X + x*b.Dx()/w
			x1 := max(x0+1, b.Min.X+(x+1)*b.Dx()/w)
			var r, g, bl, a, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					pr, pg, pb, pa := src.At(sx, sy).RGBA()
					r, g, bl, a, n = r+uint64(pr), g+uint64(pg), bl+uint64(pb), a+uint64(pa), n+1
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(bl / n >> 8), uint8(a / n >> 8)})
		}
	}
	return out
}
