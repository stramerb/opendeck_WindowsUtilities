// Renders sample keys into a preview PNG (development aid, runs on any OS).
package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

func main() {
	render.ScanFonts([]string{"/usr/share/fonts/truetype/dejavu", "/usr/share/fonts/truetype/liberation"})
	auto := render.SizeMode{Mode: "auto"}
	base := render.Style{BgMode: "solid", Bg: "#1f2937", Bg2: "#111827", OffBg: "#374151", Icon: "#ffffff", OffIcon: "#9ca3af",
		Text: "#ffffff", Font: "DejaVu Sans", IconScale: 1, TextScale: 1, Overall: 1, Stroke: 2, ShowIcon: true, ShowLabel: true,
		ShowValue: true, ShowDetail: true, Label: auto, Value: auto, Detail: auto,
		GraphColor: "#38bdf8", GraphStyle: "area", WarnColor: "#ca8a04", CritColor: "#b91c1c", LevelOn: "bg"}
	mon := base
	mon.Label = render.SizeMode{Mode: "fixed", Px: 17}
	mon.Value = render.SizeMode{Mode: "stable", Max: 44}
	mon.Detail = render.SizeMode{Mode: "fixed", Px: 14}
	red := base
	red.Bg, red.BgMode, red.Bg2 = "#991b1b", "gradient", "#450a0a"
	blue := base
	blue.Bg = "#1d4ed8"
	mute := base
	mute.OffBg, mute.OffIcon = "#b91c1c", "#ffffff"
	bars := mon
	bars.GraphStyle, bars.GraphMarks = "bars", true
	net := mon
	net.Bg, net.GraphColor, net.Graph2Color, net.ShowIcon = "#000000", "#22c55e", "#f59e0b", false
	green := mon
	green.Bg, green.GraphColor = "#000000", "#22c55e"
	txt := mon
	txt.LevelOn = "text"
	type kv struct {
		v render.View
		s render.Style
	}
	g := []float64{12, 18, 25, 22, 40, 55, 48, 30, 35, 62, 70, 52, 44, 38, 41}
	keys := []kv{
		{render.View{Icon: "power", Label: "Shutdown"}, red},
		{render.View{Icon: "power", Label: "Hold…", Progress: 0.6}, red},
		{render.View{Icon: "timer-off", Value: "14:59", Label: "Cancel"}, base},
		{render.View{Icon: "bluetooth-off", Label: "Bluetooth", Off: true}, blue},
		{render.View{Icon: "mic-off", Label: "Mic Off", Off: true}, mute},
		{render.View{Icon: "cpu", Label: "CPU", LabelTop: true, Value: "37 %", ValueRef: "100 %", Graph: g, GraphMax: 100}, mon},
		{render.View{Icon: "memory-stick", Label: "RAM", LabelTop: true, Value: "62 %", ValueRef: "100 %", Sub: "9.9 / 16 GB", Level: 1}, mon},
		{render.View{Label: "Network", LabelTop: true, Lines: []string{"↓\t3.7 MB/s", "↑\t0.2 MB/s"}, LineRef: "↑\t888.8 MB/s", Graph: g, Graph2: []float64{2, 3, 2, 5, 4, 3, 8, 6, 4, 3, 5, 9, 4, 3, 2}}, net},
		{render.View{Icon: "list-ordered", Label: "Top CPU", LabelTop: true, Lines: []string{"chrome\t23%", "Code\t11%", "Discord\t4%"}, LineRef: "WWWWWWWW\t100%"}, mon},
		{render.View{Icon: "clock", LabelTop: true, Value: "21:58", ValueRef: "23:58", Sub: "Tue Dec 15"}, mon},
		{render.View{Rows: []render.Row{{Label: "CPU", Value: "9 %", Frac: 0.09}, {Label: "CPU Clock", Value: "4.63 GHz", Frac: 0.84}}}, green},
		{render.View{Icon: "shield-check", Label: "VPN", LabelTop: true, Value: "VPN on", ValueRef: "Other IP", Sub: "ProtonVPN"}, mon},
		{render.View{Icon: "radar", Label: "Ping 1.1.1.1", LabelTop: true, Value: "14 ms", ValueRef: "888 ms", Sub: "± 2 ms · 0% loss", Level: 2}, txt},
		{render.View{Icon: "mic", Label: "Mic Check", LabelTop: true, Value: "Press", ValueRef: "Press", Sub: "10 s test"}, mon},
		{render.View{Icon: "activity", Label: "Plugin", LabelTop: true, Value: "0.3 %", ValueRef: "88.8 %", Sub: "RAM 24 MB"}, mon},
		{render.View{Icon: "settings", Label: "Settings"}, base},
	}
	cols := 4
	out := image.NewRGBA(image.Rect(0, 0, cols*152, ((len(keys)+cols-1)/cols)*152))
	for i, k := range keys {
		b, err := render.Render(k.v, k.s)
		if err != nil {
			panic(err)
		}
		img, _ := png.Decode(bytes.NewReader(b))
		x, y := (i%cols)*152+4, (i/cols)*152+4
		draw.Draw(out, image.Rect(x, y, x+144, y+144), img, image.Point{}, draw.Src)
	}
	f, _ := os.Create(os.Args[1])
	png.Encode(f, out)
	f.Close()
}
