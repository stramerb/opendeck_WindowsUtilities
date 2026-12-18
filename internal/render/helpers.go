package render

import (
	"bytes"
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/fogleman/gg"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"golang.org/x/image/font"
)

//go:embed icons/*.svg
var iconFS embed.FS

var _ = fmt.Sprint

var (
	iconMu    sync.Mutex
	iconCache = map[string]string{}
	innerRe   = regexp.MustCompile(`(?s)<svg[^>]*>(.*)</svg>`)
	dAttrRe   = regexp.MustCompile(`d="[^"]*"`)
	tokRe     = regexp.MustCompile(`[MmLlHhVvCcSsQqTtAaZz]|[-+]?(?:\d*\.\d+|\d+\.?)(?:[eE][-+]?\d+)?`)
)

// normalizePath writes every path command explicitly (oksvg cannot handle
// implicitly repeated commands such as several arcs after one "a").
func normalizePath(d string) string {
	argc := map[byte]int{'m': 2, 'l': 2, 'h': 1, 'v': 1, 'c': 6, 's': 4, 'q': 4, 't': 2, 'a': 7, 'z': 0}
	toks := tokRe.FindAllString(d, -1)
	var out []string
	var cmd byte
	n := 0
	for _, t := range toks {
		c := t[0]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			cmd, n = c, 0
			out = append(out, t)
			continue
		}
		lc := cmd | 0x20
		if k := argc[lc]; k > 0 && n > 0 && n%k == 0 {
			rep := cmd
			if lc == 'm' { // implicit lineto after moveto
				rep = cmd - 1 // M→L, m→l
			}
			out = append(out, string(rep))
			cmd, n = rep, 0
		}
		out = append(out, t)
		n++
	}
	return strings.Join(out, " ")
}

// HasIcon reports whether an icon with that name is embedded.
func HasIcon(name string) bool {
	_, err := iconFS.ReadFile("icons/" + name + ".svg")
	return err == nil
}

func iconInner(name string) string {
	iconMu.Lock()
	defer iconMu.Unlock()
	if s, ok := iconCache[name]; ok {
		return s
	}
	data, err := iconFS.ReadFile("icons/" + name + ".svg")
	inner := ""
	if err == nil {
		if m := innerRe.FindSubmatch(data); m != nil {
			inner = dAttrRe.ReplaceAllStringFunc(string(m[1]), func(a string) string {
				return `d="` + normalizePath(a[3:len(a)-1]) + `"`
			})
		}
	}
	iconCache[name] = inner
	return inner
}

func drawIcon(dc *gg.Context, name string, col color.Color, x, y float64, size int, stroke float64) {
	inner := iconInner(name)
	if inner == "" || size <= 0 {
		return
	}
	hex := toHex(col)
	inner = strings.ReplaceAll(inner, "currentColor", hex)
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24">` +
		`<g fill="none" stroke="` + hex + `" stroke-width="` + strconv.FormatFloat(clamp(stroke, 0.5, 4), 'f', 2, 64) +
		`" stroke-linecap="round" stroke-linejoin="round">` + inner + `</g></svg>`
	icon, err := oksvg.ReadIconStream(strings.NewReader(svg), oksvg.IgnoreErrorMode)
	if err != nil {
		return
	}
	icon.SetTarget(x, y, float64(size), float64(size))
	img, ok := dc.Image().(*image.RGBA)
	if !ok {
		return
	}
	scanner := rasterx.NewScannerGV(Size, Size, img, img.Bounds())
	raster := rasterx.NewDasher(Size, Size, scanner)
	icon.Draw(raster, 1.0)
}

// ---------- text helpers ----------

func measure(face font.Face, s string) float64 {
	return float64(font.MeasureString(face, s)) / 64
}

func truncate(face font.Face, s string, maxW float64) string {
	if measure(face, s) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && measure(face, string(r)+"…") > maxW {
		r = r[:len(r)-1]
	}
	return strings.TrimRight(string(r), " ") + "…"
}

// ---------- color helpers ----------

func parseHex(s, def string) color.RGBA {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		s = def
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		v, _ = strconv.ParseUint(def[1:], 16, 32)
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func toHex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func darken(c color.RGBA, f float64) color.RGBA {
	return color.RGBA{uint8(float64(c.R) * f), uint8(float64(c.G) * f), uint8(float64(c.B) * f), 255}
}

func withAlpha(c color.Color, a float64) color.NRGBA {
	r, g, b, _ := c.RGBA()
	return color.NRGBA{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8), uint8(clamp(a, 0, 1) * 255)}
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

func nz(v, def float64) float64 {
	if v == 0 || math.IsNaN(v) {
		return def
	}
	return v
}

func ftoa(f float64) string { return strconv.FormatFloat(f, 'f', 1, 64) }

// RenderIcon draws a single icon on a transparent square (used for the manifest icons).
func RenderIcon(name, hex string, size int, stroke float64) ([]byte, error) {
	dc := gg.NewContext(Size, Size)
	drawIcon(dc, name, parseHex(hex, "#ffffff"), 0, 0, Size, stroke)
	src := dc.Image()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	// box filter downscale
	f := float64(Size) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a, n float64
			for sy := int(float64(y) * f); sy < int(float64(y+1)*f); sy++ {
				for sx := int(float64(x) * f); sx < int(float64(x+1)*f); sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, b, a, n = r+float64(cr), g+float64(cg), b+float64(cb), a+float64(ca), n+1
				}
			}
			if n == 0 || a == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{uint8(r / a * 255), uint8(g / a * 255), uint8(b / a * 255), uint8(a / n / 257)})
		}
	}
	var buf bytes.Buffer
	err := png.Encode(&buf, dst)
	return buf.Bytes(), err
}

// Scale returns the PNG downscaled to size×size (for 72 px key images).
func Scale(pngData []byte, size int) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, err
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	f := float64(src.Bounds().Dx()) / float64(size)
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, n uint32
			for sy := int(float64(y) * f); sy < int(float64(y+1)*f); sy++ {
				for sx := int(float64(x) * f); sx < int(float64(x+1)*f); sx++ {
					cr, cg, cb, _ := src.At(sx, sy).RGBA()
					r, g, b, n = r+cr, g+cg, b+cb, n+1
				}
			}
			dst.Set(x, y, color.RGBA{uint8(r / n >> 8), uint8(g / n >> 8), uint8(b / n >> 8), 255})
		}
	}
	var buf bytes.Buffer
	err = png.Encode(&buf, dst)
	return buf.Bytes(), err
}
