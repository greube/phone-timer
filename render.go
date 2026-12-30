package main

import (
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed assets/digits.ttf
var digitsTTF []byte

//go:embed assets/label.ttf
var labelTTF []byte

var (
	digitsFont = mustFont(digitsTTF)
	labelFont  = mustFont(labelTTF)
	faces      = map[faceKey]font.Face{}
	faceMu     sync.Mutex
	bg         = map[string]color.RGBA{
		"run": {0, 110, 50, 255}, "soon": {0, 80, 180, 255}, "over": {204, 0, 0, 255}, "paused": {70, 70, 70, 255},
		"address": {17, 17, 17, 255}, "identify": {0, 80, 160, 255},
	}
)

type faceKey struct {
	f  *sfnt.Font
	px int
}

func mustFont(b []byte) *sfnt.Font {
	f, err := opentype.Parse(b)
	if err != nil {
		panic(err)
	}
	return f
}

func face(f *sfnt.Font, px float64) font.Face {
	faceMu.Lock()
	defer faceMu.Unlock()
	k := faceKey{f, max(4, int(px))}
	if faces[k] == nil {
		if len(faces) > 200 {
			faces = map[faceKey]font.Face{}
		}
		faces[k], _ = opentype.NewFace(f, &opentype.FaceOptions{Size: float64(k.px), DPI: 72})
	}
	return faces[k]
}

func at(im draw.Image, f font.Face, s string, x, y float64) {
	d := font.Drawer{Dst: im, Src: image.White, Face: f, Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}
	d.DrawString(s)
}

func width(f font.Face, s string) float64 { return float64(font.MeasureString(f, s)) / 64 }

// digits draws the time in fixed-width cells so it never jitters. Returns nothing outside x0..x1.
func digits(im draw.Image, s string, x0, x1, h float64) {
	const capH = 0.714 // Open Sans digit height per em
	units := 0.0
	cell := func(r rune) float64 {
		if r == ':' && len(s) > 6 {
			return 0.5
		}
		return 1
	}
	for _, r := range s {
		units += cell(r)
	}
	dh := h * 0.635 // same digit height as the original bar
	pitch := dh * 0.77
	if w := (x1 - x0) * 0.94; units*pitch > w {
		pitch = w / units
		dh = pitch / 0.77
	}
	f := face(digitsFont, dh/capH)
	x, y := (x0+x1-units*pitch)/2, h/2+dh/2
	for _, r := range s {
		c := cell(r) * pitch
		g := string(r)
		at(im, f, g, x+(c-width(f, g))/2, y)
		x += c
	}
}

func wrap(f font.Face, words []string, w float64) (lines []string, ok bool) {
	ok = true
	for _, wd := range words {
		if width(f, wd) > w {
			ok = false
		}
		if n := len(lines); n > 0 && width(f, lines[n-1]+" "+wd) <= w {
			lines[n-1] += " " + wd
		} else {
			lines = append(lines, wd)
		}
	}
	return
}

func label(im draw.Image, s string, x0, x1, h float64) {
	s = strings.Map(func(r rune) rune { // drop characters the font cannot draw
		var b sfnt.Buffer
		if i, err := labelFont.GlyphIndex(&b, r); err != nil || i == 0 {
			return -1
		}
		return r
	}, s)
	words := strings.Fields(s)
	if len(words) == 0 {
		return
	}
	for px := h * 0.415; ; px *= 0.95 {
		f := face(labelFont, px)
		lines, ok := wrap(f, words, x1-x0)
		lh := px * 1.0
		if (!ok || float64(len(lines))*lh > h*0.9) && px > h*0.08 {
			continue
		}
		y := h/2 - float64(len(lines))*lh/2 + lh*0.5 + px*0.36
		for _, l := range lines {
			at(im, f, l, (x0+x1-width(f, l))/2, y)
			y += lh
		}
		return
	}
}

func render(fr Frame, w, h int) *image.RGBA {
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Bounds(), image.NewUniform(bg[fr.Mode]), image.Point{}, draw.Src)
	W, H := float64(w), float64(h)
	switch fr.Mode {
	case "identify":
		label(im, fr.Label, W*0.05, W*0.95, H)
	case "address":
		x := W * 0.03
		if q, err := qrcode.New(fr.Text, qrcode.Medium); err == nil {
			n := len(q.Bitmap())
			px := int(math.Max(1, math.Floor(H*0.94/float64(n))))
			o := (h - n*px) / 2
			for r, row := range q.Bitmap() {
				for c, dark := range row {
					col := color.White
					if dark {
						col = color.Black
					}
					draw.Draw(im, image.Rect(o+c*px, o+r*px, o+(c+1)*px, o+(r+1)*px), image.NewUniform(col), image.Point{}, draw.Src)
				}
			}
			x = float64(o+n*px) + W*0.02
		}
		f := face(labelFont, H*0.15)
		at(im, f, "Scan to control the timer, or open", x, H*0.38)
		px := H * 0.3
		for px > 8 && width(face(labelFont, px), fr.Text) > W*0.97-x {
			px *= 0.95
		}
		at(im, face(labelFont, px), fr.Text, x, H*0.74)
	default:
		if fr.Label == "" {
			digits(im, fr.Text, 0, W, H)
		} else {
			digits(im, fr.Text, 0, W*0.6, H)
			label(im, fr.Label, W*0.64, W*0.985, H)
		}
	}
	return im
}
