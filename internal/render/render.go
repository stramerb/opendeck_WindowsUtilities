// Package render draws 144×144 key images: background, Lucide icon, text parts, tables, bars and graphs.
package render

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"
)

const Size = 144

// SizeMode controls how one text part gets its font size.
//
//	auto   – fills the key (shared with the other auto parts)
//	minmax – like auto, clamped to Min…Max px
//	fixed  – always Px
//	stable – sized for the widest expected value (View.ValueRef) so it never jumps
type SizeMode struct {
	Mode         string
	Px, Min, Max float64
}

// Style holds everything the user can configure in the "Appearance" section.
type Style struct {
	BgMode      string // "solid" | "gradient"
	Bg, Bg2     string
	OffBg       string
	Icon        string
	OffIcon     string
	Text        string
	Font        string
	Bold        bool
	IconScale   float64 // 0.3 … 2.5
	TextScale   float64 // weighting of auto text parts
	Overall     float64 // 0.3 … 1
	Stroke      float64
	ShowIcon    bool
	ShowLabel   bool
	ShowValue   bool
	ShowDetail  bool
	Label       SizeMode
	Value       SizeMode
	Detail      SizeMode
	GraphColor  string
	Graph2Color string
	GraphStyle  string // area | line | bars
	GraphMarks  bool   // mark min / max
	WarnColor   string // level 1
	CritColor   string // level 2
	LevelOn     string // bg | text | graph
}

// Row is one half of a dual display.
type Row struct {
	Label, Value string
	Frac         float64 // 0…1 bar, <0 = no bar
	Level        int
}

// View is what one key should show right now.
type View struct {
	Icon     string
	Off      bool
	Level    int // 0 normal, 1 warn, 2 critical
	Label    string
	LabelTop bool
	Value    string
	ValueRef string   // widest expected value, for SizeMode "stable"
	Sub      string   // detail line
	Lines    []string // list; "left\tright" is drawn as a table row
	LineRef  string
	Rows     []Row // dual display (replaces icon/value/lines)
	Graph    []float64
	GraphMax float64
	Graph2   []float64 // second series on the same scale (upload / write), drawn as a line
	Progress float64
}

// Key returns a string that changes whenever the rendered image would change.
func (v View) Key(s Style) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%+v|%q|%+v|", s, v.Lines, v.Rows)
	fmt.Fprintf(&b, "%s|%v|%d|%s|%v|%s|%s|%s|%s|%.3f|%.2f|", v.Icon, v.Off, v.Level, v.Label, v.LabelTop, v.Value, v.ValueRef, v.Sub, v.LineRef, v.GraphMax, v.Progress)
	for _, g := range v.Graph {
		b.WriteString(strconv.FormatFloat(g, 'f', 2, 64))
		b.WriteByte(',')
	}
	b.WriteByte('|')
	for _, g := range v.Graph2 {
		b.WriteString(strconv.FormatFloat(g, 'f', 2, 64))
		b.WriteByte(',')
	}
	return b.String()
}

type item struct {
	kind string // icon | label | value | sub | line
	text string
	base float64
	w    float64
	sm   SizeMode
	ref  string
	px   float64
	auto bool
}

const (
	pad     = 8.0
	lineH   = 1.18
	gapPx   = 3.0
	maxGrow = 2.6
	maxW    = Size - 2*pad + 4
)

// Render draws the view and returns PNG bytes.
func Render(v View, s Style) ([]byte, error) {
	dc := gg.NewContext(Size, Size)

	levelCol := color.RGBA{}
	if v.Level == 1 {
		levelCol = parseHex(s.WarnColor, "#ca8a04")
	} else if v.Level >= 2 {
		levelCol = parseHex(s.CritColor, "#b91c1c")
	}
	target := s.LevelOn
	if target == "" {
		target = "bg"
	}

	// ---- background ----
	bg1, bg2 := parseHex(s.Bg, "#1f2937"), parseHex(s.Bg2, "#111827")
	grad := s.BgMode == "gradient"
	if v.Off {
		bg1, bg2, grad = parseHex(s.OffBg, "#374151"), darken(parseHex(s.OffBg, "#374151"), 0.75), true
	}
	if v.Level > 0 && target == "bg" {
		bg1, bg2, grad = levelCol, darken(levelCol, 0.75), true
	}
	if grad {
		g := gg.NewLinearGradient(0, 0, 0, Size)
		g.AddColorStop(0, bg1)
		g.AddColorStop(1, bg2)
		dc.SetFillStyle(g)
	} else {
		dc.SetColor(bg1)
	}
	dc.DrawRectangle(0, 0, Size, Size)
	dc.Fill()

	graphCol := parseHex(s.GraphColor, "#38bdf8")
	textCol := color.Color(parseHex(s.Text, "#ffffff"))
	if v.Level > 0 && target == "graph" {
		graphCol = levelCol
	}
	if v.Level > 0 && target == "text" {
		textCol = levelCol
	}
	iconCol := color.Color(parseHex(s.Icon, "#ffffff"))
	if v.Off {
		iconCol = parseHex(s.OffIcon, "#9ca3af")
	}

	if len(v.Graph) > 1 && len(v.Rows) == 0 {
		mx := v.GraphMax
		if len(v.Graph2) > 1 && mx <= 0 { // shared scale for both series
			for _, p := range append(append([]float64{}, v.Graph...), v.Graph2...) {
				mx = math.Max(mx, p)
			}
			mx *= 1.15
		}
		drawGraph(dc, v.Graph, mx, graphCol, s.GraphStyle, s.GraphMarks, s)
		if len(v.Graph2) > 1 {
			drawGraph(dc, v.Graph2, mx, parseHex(s.Graph2Color, "#f59e0b"), "line", false, s)
		}
	}

	if len(v.Rows) > 0 {
		drawRows(dc, v, s, textCol, graphCol, levelCol, target)
	} else {
		drawStack(dc, v, s, iconCol, textCol)
	}

	if v.Progress > 0 {
		p := clamp(v.Progress, 0, 1)
		dc.SetColor(withAlpha(textCol, 0.25))
		dc.DrawRoundedRectangle(pad, Size-pad-5, Size-2*pad, 5, 2.5)
		dc.Fill()
		dc.SetColor(textCol)
		dc.DrawRoundedRectangle(pad, Size-pad-5, (Size-2*pad)*p, 5, 2.5)
		dc.Fill()
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, dc.Image()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- vertical stack (icon / label / value / lines / detail) ----------

func drawStack(dc *gg.Context, v View, s Style, iconCol, textCol color.Color) {
	is, ts := clamp(nz(s.IconScale, 1), 0.3, 2.5), clamp(nz(s.TextScale, 1), 0.3, 2.5)
	hasValue := (v.Value != "" && s.ShowValue) || len(v.Lines) > 0
	label := v.Label
	if !s.ShowLabel {
		label = ""
	}
	var items []item
	if s.ShowIcon && v.Icon != "" {
		base := 74.0
		if hasValue {
			base = 34
		}
		items = append(items, item{kind: "icon", text: v.Icon, base: base, w: is, sm: SizeMode{Mode: "auto"}})
	}
	if label != "" && v.LabelTop {
		items = append(items, item{kind: "label", text: label, base: 19, w: ts, sm: s.Label})
	}
	if v.Value != "" && s.ShowValue {
		items = append(items, item{kind: "value", text: v.Value, base: 40, w: ts, sm: s.Value, ref: v.ValueRef})
	}
	for _, l := range v.Lines {
		items = append(items, item{kind: "line", text: l, base: 17, w: ts, sm: s.Value, ref: v.LineRef})
	}
	if v.Sub != "" && s.ShowDetail {
		items = append(items, item{kind: "sub", text: v.Sub, base: 17, w: ts, sm: s.Detail})
	}
	if label != "" && !v.LabelTop {
		items = append(items, item{kind: "label", text: label, base: 19, w: ts, sm: s.Label})
	}
	if len(items) == 0 {
		return
	}

	avail := Size - 2*pad
	if v.Progress > 0 {
		avail -= 8
	}
	gaps := gapPx * float64(len(items)-1)

	// phase 1: parts with an explicit size
	fixedH, autoSum := 0.0, 0.0
	for i := range items {
		it := &items[i]
		switch it.sm.Mode {
		case "fixed":
			if it.sm.Px > 0 {
				it.px = it.sm.Px
			}
		case "stable":
			ref := it.ref
			if ref == "" {
				ref = it.text
			}
			face := faceFor(s.Font, s.Bold || it.kind == "value", 100)
			w := measure(face, ref)
			if it.kind == "line" && strings.Contains(ref, "\t") {
				w = measure(face, strings.ReplaceAll(ref, "\t", "  "))
			}
			if w > 0 {
				it.px = (Size - 2*pad) / w * 100
			}
			mx := it.sm.Max
			if mx <= 0 {
				mx = 52
			}
			it.px = math.Min(it.px, mx)
			if it.sm.Min > 0 {
				it.px = math.Max(it.px, it.sm.Min)
			}
		}
		if it.px > 0 {
			fixedH += it.px * lineH
		} else {
			it.auto = true
			autoSum += it.base * it.w * lineH
		}
	}

	// phase 2: auto parts share the rest
	if autoSum > 0 {
		f := math.Max(0.05, (avail-gaps-fixedH)/autoSum)
		for _, it := range items {
			if !it.auto {
				continue
			}
			var wAt1 float64
			switch it.kind {
			case "icon":
				wAt1 = it.base * it.w
			case "value":
				wAt1 = measure(faceFor(s.Font, true, 100), it.text) * it.base * it.w / 100
			default:
				continue // truncated instead
			}
			if wAt1 > 0 {
				f = math.Min(f, (Size-2*pad)/wAt1)
			}
		}
		f = math.Min(f, maxGrow) * clamp(nz(s.Overall, 1), 0.3, 1)
		for i := range items {
			it := &items[i]
			if !it.auto {
				continue
			}
			it.px = it.base * it.w * f
			if it.sm.Mode == "minmax" {
				if it.sm.Min > 0 {
					it.px = math.Max(it.px, it.sm.Min)
				}
				if it.sm.Max > 0 {
					it.px = math.Min(it.px, it.sm.Max)
				}
			}
		}
	}

	// phase 3: never overflow the key
	total := gaps
	for _, it := range items {
		total += it.px * lineH
	}
	if total > avail {
		k := (avail - gaps) / (total - gaps)
		for i := range items {
			items[i].px *= k
		}
		total = avail
	}

	y := (Size - total) / 2
	if v.Progress > 0 {
		y -= 4
	}
	for _, it := range items {
		h := it.px * lineH
		cy := y + h/2
		if it.kind == "icon" {
			sz := int(math.Round(it.px))
			drawIcon(dc, it.text, iconCol, Size/2-float64(sz)/2, cy-float64(sz)/2, sz, nz(s.Stroke, 2))
		} else {
			col := textCol
			if it.kind == "label" || it.kind == "sub" {
				col = withAlpha(textCol, 0.85)
			}
			drawText(dc, s, it, col, cy)
		}
		y += h + gapPx
	}
}

func drawText(dc *gg.Context, s Style, it item, col color.Color, cy float64) {
	bold := s.Bold || it.kind == "value"
	face := faceFor(s.Font, bold, it.px)
	dc.SetColor(col)
	m := face.Metrics()
	base := cy + (float64(m.Ascent)/64-float64(m.Descent)/64)/2

	if it.kind == "line" && strings.Contains(it.text, "\t") { // table row: left … right
		parts := strings.SplitN(it.text, "\t", 2)
		dc.SetFontFace(face)
		rw := measure(face, parts[1])
		left := truncate(face, parts[0], maxW-rw-8)
		dc.DrawString(left, pad-2, base)
		dc.DrawString(parts[1], Size-pad+2-rw, base)
		return
	}
	if it.kind != "value" && (it.sm.Mode == "" || it.sm.Mode == "auto" || it.sm.Mode == "minmax") {
		// shrink long captions a little before cutting them with "…"
		if w := measure(face, it.text); w > maxW {
			face = faceFor(s.Font, bold, math.Max(it.px*0.6, it.px*maxW/w))
		}
	}
	dc.SetFontFace(face)
	txt := truncate(face, it.text, maxW)
	w := measure(face, txt)
	dc.DrawString(txt, Size/2-w/2, base)
}

// ---------- dual display ----------

func drawRows(dc *gg.Context, v View, s Style, textCol, barCol, levelCol color.Color, target string) {
	n := len(v.Rows)
	if n > 2 {
		n = 2
	}
	rowH := (Size - 2*pad) / float64(n)
	ts := clamp(nz(s.TextScale, 1), 0.5, 1.6)
	lpx, vpx := 14.0*ts, 19.0*ts
	if s.Label.Mode == "fixed" && s.Label.Px > 0 {
		lpx = s.Label.Px
	}
	if s.Value.Mode == "fixed" && s.Value.Px > 0 {
		vpx = s.Value.Px
	}
	if !s.ShowLabel && s.Value.Mode != "fixed" {
		vpx *= 1.2
	}
	const barH, gap = 6.0, 4.0
	room := Size - 2*pad + 4
	for i := 0; i < n; i++ {
		r := v.Rows[i]
		tc, bc := textCol, barCol
		if r.Level > 0 {
			lc := parseHex(s.WarnColor, "#ca8a04")
			if r.Level >= 2 {
				lc = parseHex(s.CritColor, "#b91c1c")
			}
			if target == "text" {
				tc = lc
			} else {
				bc = lc
			}
		}
		vf := faceFor(s.Font, true, vpx)
		if w := measure(vf, r.Value); w > room { // shrink long values so they always fit
			vf = faceFor(s.Font, true, math.Max(9, vpx*room/w))
			if measure(vf, r.Value) > room {
				r.Value = truncate(vf, r.Value, room)
			}
		}
		lf := faceFor(s.Font, s.Bold, lpx)
		asc := func(f font.Face) float64 { return float64(f.Metrics().Ascent) / 64 }
		hasBar := r.Frac >= 0
		// block: [caption] [bar] [value]  (without caption: [value] [bar])
		h := asc(vf)
		if s.ShowLabel {
			h += asc(lf) + gap
		}
		if hasBar {
			h += barH + gap
		}
		y := pad + float64(i)*rowH + (rowH-h)/2
		valW := measure(vf, r.Value)
		drawBar := func() {
			if !hasBar {
				return
			}
			dc.SetColor(withAlpha(textCol, 0.18))
			dc.DrawRoundedRectangle(pad, y, Size-2*pad, barH, barH/2)
			dc.Fill()
			dc.SetColor(bc)
			dc.DrawRoundedRectangle(pad, y, math.Max(barH, (Size-2*pad)*clamp(r.Frac, 0, 1)), barH, barH/2)
			dc.Fill()
			y += barH + gap
		}
		if s.ShowLabel {
			dc.SetFontFace(lf)
			dc.SetColor(withAlpha(tc, 0.85))
			dc.DrawString(truncate(lf, r.Label, room), pad-2, y+asc(lf))
			y += asc(lf) + gap
			drawBar()
			dc.SetFontFace(vf)
			dc.SetColor(tc)
			dc.DrawString(r.Value, Size-pad+2-valW, y+asc(vf))
		} else {
			dc.SetFontFace(vf)
			dc.SetColor(tc)
			dc.DrawString(r.Value, pad-2, y+asc(vf))
			y += asc(vf) + gap
			drawBar()
		}
	}
}

// ---------- graph ----------

func drawGraph(dc *gg.Context, pts []float64, max float64, col color.Color, style string, marks bool, s Style) {
	if max <= 0 {
		for _, p := range pts {
			max = math.Max(max, p)
		}
		max *= 1.15
	}
	if max <= 0 {
		max = 1
	}
	top := Size * 0.42
	h := Size - top
	n := len(pts)
	step := float64(Size) / float64(n-1)
	ys := make([]float64, n)
	for i, p := range pts {
		ys[i] = Size - clamp(p/max, 0, 1)*h
	}
	switch style {
	case "bars":
		bw := float64(Size) / float64(n)
		dc.SetColor(withAlpha(col, 0.45))
		for i := range pts {
			dc.DrawRectangle(float64(i)*bw+0.5, ys[i], bw-1, Size-ys[i])
		}
		dc.Fill()
	default:
		if style != "line" {
			dc.NewSubPath()
			dc.MoveTo(0, Size)
			for i := range pts {
				dc.LineTo(float64(i)*step, ys[i])
			}
			dc.LineTo(Size, Size)
			dc.ClosePath()
			dc.SetColor(withAlpha(col, 0.30))
			dc.Fill()
		}
		dc.NewSubPath()
		for i := range pts {
			if i == 0 {
				dc.MoveTo(0, ys[0])
			} else {
				dc.LineTo(float64(i)*step, ys[i])
			}
		}
		dc.SetLineWidth(2.5)
		dc.SetColor(withAlpha(col, 0.9))
		dc.Stroke()
	}
	if marks {
		lo, hi := 0, 0
		for i := range pts {
			if pts[i] < pts[lo] {
				lo = i
			}
			if pts[i] > pts[hi] {
				hi = i
			}
		}
		x := func(i int) float64 {
			if style == "bars" {
				return (float64(i) + 0.5) * float64(Size) / float64(n)
			}
			return float64(i) * step
		}
		dc.SetColor(color.White)
		dc.DrawCircle(clamp(x(hi), 3, Size-3), ys[hi], 3.2)
		dc.Fill()
		dc.SetColor(withAlpha(col, 1))
		dc.DrawCircle(clamp(x(lo), 3, Size-3), ys[lo], 3.2)
		dc.Fill()
	}
}

var _ font.Face
