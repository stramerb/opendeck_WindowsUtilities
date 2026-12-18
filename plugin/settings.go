//go:build windows

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

// ---------- typed access to the free-form settings object ----------

func (k *Key) raw(name string) (any, bool) {
	v, ok := k.settings[name]
	if !ok || v == nil {
		return nil, false
	}
	if s, isStr := v.(string); isStr && strings.TrimSpace(s) == "" {
		return nil, false
	}
	return v, true
}

func (k *Key) str(name string) string {
	if v, ok := k.raw(name); ok {
		switch t := v.(type) {
		case string:
			return strings.TrimSpace(t)
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		case bool:
			return strconv.FormatBool(t)
		}
	}
	return k.def(name)
}

func (k *Key) num(name string) float64 {
	if v, ok := k.raw(name); ok {
		switch t := v.(type) {
		case float64:
			return t
		case string:
			if f, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(t), ",", "."), 64); err == nil {
				return f
			}
		case bool:
			if t {
				return 1
			}
			return 0
		}
	}
	f, _ := strconv.ParseFloat(k.def(name), 64)
	return f
}

func (k *Key) flag(name string) bool {
	if v, ok := k.raw(name); ok {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return t == "true" || t == "1"
		case float64:
			return t != 0
		}
	}
	return k.def(name) == "true"
}

// ---------- defaults ----------

var baseDefaults = map[string]string{
	"bgMode": "solid", "bgColor": "#1f2937", "bgColor2": "#0b1220",
	"iconColor": "#ffffff", "textColor": "#ffffff",
	"offBgColor": "#374151", "offIconColor": "#9ca3af",
	"graphColor": "#38bdf8", "graphColor2": "#f59e0b", "warnColor": "#ca8a04", "critColor": "#b91c1c", "levelOn": "bg",
	"graphStyle": "area", "graphMarks": "false", "graphSpan": "60",
	"showDetail": "true",
	"labelMode":  "auto", "labelPx": "18", "labelMin": "12", "labelMax": "28",
	"valueMode": "auto", "valuePx": "32", "valueMin": "16", "valueMax": "44",
	"detailMode": "auto", "detailPx": "15", "detailMin": "11", "detailMax": "22",
	"longPress": "auto", "timerMode": "minutes", "timeAt": "23:00",
	"layout": "single", "metric2": "ram",
	"ramUnit": "pct", "diskValue": "free", "rateUnit": "auto", "rateDec": "1", "rateLayout": "lines", "showArrows": "true",
	"showName": "true", "showTopVal": "true", "nameLen": "10", "topDec": "0",
	"pingDetail": "both", "netAdapter": "", "loadOf": "plugin", "homeIP": "", "fmt": "", "fmtDetail": "",
	"font": "Segoe UI", "bold": "false",
	"iconSize": "100", "textSize": "100", "overallSize": "100", "stroke": "2",
	"showIcon": "true", "showLabel": "true",
	"confirm": "none",
	"minutes": "60", "timerAction": "shutdown", "warnMin": "5",
	"planMode":   "cycle",
	"autoOffMin": "0", "keepDisplay": "true",
	"volMode": "up", "volStep": "5", "volTarget": "30", "showValue": "true",
	"micMode":  "toggle",
	"mediaFn":  "playpause",
	"showSize": "true",
	"shotMode": "region",
	"page":     "",
	"lockKey":  "caps",
	"metric":   "cpu", "interval": "2", "graph": "true", "warnBelow": "false",
	"drive": "C:", "ioMode": "both", "netMode": "both", "host": "1.1.1.1",
	"topBy": "cpu", "topMode": "rank", "rank": "1", "listCount": "3",
	"diskUnit": "gb", "seconds": "false", "tz": "",
}

// per-action overrides (colors chosen so every action is recognisable out of the box)
var actionDefaults = map[string]map[string]string{
	"shutdown":        {"bgColor": "#991b1b", "confirm": "hold"},
	"restart":         {"bgColor": "#c2410c", "confirm": "hold"},
	"advancedrestart": {"bgColor": "#92400e", "confirm": "hold"},
	"logoff":          {"bgColor": "#4338ca", "confirm": "hold"},
	"lock":            {"bgColor": "#1e40af"},
	"shutdowntimer":   {"bgColor": "#7c2d12"},
	"powerplan":       {"bgColor": "#4d7c0f"},
	"keepawake":       {"bgColor": "#b45309"},
	"speakermute":     {"offBgColor": "#b91c1c", "offIconColor": "#ffffff"},
	"micmute":         {"offBgColor": "#b91c1c", "offIconColor": "#ffffff"},
	"bluetooth":       {"bgColor": "#1d4ed8"},
	"wifi":            {"bgColor": "#0369a1"},
	"hotspot":         {"bgColor": "#0f766e"},
	"vpn":             {"bgColor": "#15803d"},
	"lockkeys":        {"bgColor": "#15803d"},
	"killwindow":      {"bgColor": "#9f1239", "confirm": "hold"},
	"recyclebin":      {"confirm": "none"},
	"sysmon":          {"labelMode": "fixed", "labelPx": "17", "valueMode": "stable", "valueMax": "44", "detailMode": "fixed", "detailPx": "14"},
}

func (k *Key) def(name string) string {
	if m := actionDefaults[k.action]; m != nil {
		if v, ok := m[name]; ok {
			return v
		}
	}
	return baseDefaults[name]
}

// defaultsFor is sent to the property inspector so its color pickers show the real defaults.
func defaultsFor(action string) map[string]string {
	out := map[string]string{}
	for k, v := range baseDefaults {
		out[k] = v
	}
	for k, v := range actionDefaults[action] {
		out[k] = v
	}
	return out
}

func (k *Key) style() render.Style {
	return render.Style{
		BgMode:      k.str("bgMode"),
		Bg:          k.str("bgColor"),
		Bg2:         k.str("bgColor2"),
		OffBg:       k.str("offBgColor"),
		Icon:        k.str("iconColor"),
		OffIcon:     k.str("offIconColor"),
		Text:        k.str("textColor"),
		Font:        k.str("font"),
		Bold:        k.flag("bold"),
		IconScale:   k.num("iconSize") / 100,
		TextScale:   k.num("textSize") / 100,
		Overall:     k.num("overallSize") / 100,
		Stroke:      k.num("stroke"),
		ShowIcon:    k.flag("showIcon"),
		ShowLabel:   k.flag("showLabel"),
		ShowValue:   k.action != "sysmon" || k.flag("showValue"),
		ShowDetail:  k.flag("showDetail"),
		Label:       k.sizeMode("label"),
		Value:       k.sizeMode("value"),
		Detail:      k.sizeMode("detail"),
		GraphColor:  k.str("graphColor"),
		Graph2Color: k.str("graphColor2"),
		GraphStyle:  k.str("graphStyle"),
		GraphMarks:  k.flag("graphMarks"),
		WarnColor:   k.str("warnColor"),
		CritColor:   k.str("critColor"),
		LevelOn:     k.str("levelOn"),
	}
}

func (k *Key) sizeMode(part string) render.SizeMode {
	return render.SizeMode{Mode: k.str(part + "Mode"), Px: k.num(part + "Px"), Min: k.num(part + "Min"), Max: k.num(part + "Max")}
}

// list reads a multi-select setting (array of strings).
func (k *Key) list(name string) []string {
	v, ok := k.raw(name)
	if !ok {
		return nil
	}
	var out []string
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case string:
		for _, e := range strings.Split(t, ",") {
			if e = strings.TrimSpace(e); e != "" {
				out = append(out, e)
			}
		}
	}
	return out
}

// label returns the user's caption or the given default.
func (k *Key) label(def string) string {
	if v, ok := k.raw("label"); ok {
		if s, isStr := v.(string); isStr {
			return s
		}
	}
	return def
}

// ---------- number formatting ----------

func fnum(v float64, dec int) string {
	s := strconv.FormatFloat(v, 'f', dec, 64)
	if isDE() {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// fbytes formats a byte count; dec digits only below 100.
func fbytes(b float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for b >= 1000 && i < len(units)-1 {
		b /= 1024
		i++
	}
	dec := 1
	if b >= 100 || i == 0 {
		dec = 0
	}
	return fnum(b, dec) + " " + units[i]
}

func frate(bps float64) string { return fbytes(bps) + "/s" }

func fpct(v float64) string { return fmt.Sprintf("%d %%", int(math.Round(v))) }

func fdur(d float64) string { // seconds → compact
	s := int(d)
	switch {
	case s >= 86400:
		return tr("%d d %d h", "%d T %d h", s/86400, (s%86400)/3600)
	case s >= 3600:
		return fmt.Sprintf("%d:%02d h", s/3600, (s%3600)/60)
	case s >= 60:
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d s", s)
}
