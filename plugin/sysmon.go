//go:build windows

package main

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

type metricDef struct {
	icon, label string
	minIv       time.Duration // minimum sampling interval (expensive sensors)
}

var metrics = map[string]metricDef{
	"cpu": {"cpu", "CPU", 0}, "cpucore": {"cpu", "CPU Core Max", 0}, "cpuclock": {"zap", "CPU Clock", 0},
	"ram": {"memory-stick", "RAM", 0}, "ramused": {"memory-stick", "RAM Used", 0}, "ramfree": {"memory-stick", "RAM Free", 0},
	"commit": {"layers", "Commit", 0}, "gpu": {"gpu", "GPU", 2 * time.Second}, "vram": {"gpu", "VRAM", 2 * time.Second},
	"top": {"list-ordered", "Top", 2 * time.Second}, "procs": {"list-ordered", "Processes", 2 * time.Second},
	"diskfree": {"hard-drive", "free", 0}, "diskact": {"hard-drive", "Activity", 0}, "diskio": {"hard-drive", "", 0},
	"recycle":  {"trash-2", "Recycle Bin", 0},
	"netspeed": {"arrow-down-up", "Network", 0}, "nettotal": {"arrow-down-up", "since start", 0},
	"ping": {"radar", "Ping", 0}, "online": {"globe", "Internet", 0}, "localip": {"network", "Local IP", 0},
	"publicip": {"globe", "Public IP", 0}, "wifi": {"wifi", "Wi-Fi Signal", 0}, "vpnstatus": {"shield", "VPN", 0},
	"battery": {"battery", "Battery", 0}, "batterystate": {"battery-charging", "Battery", 0}, "batterytime": {"battery", "Time Left", 0},
	"volume": {"volume-2", "Volume", 0}, "outdevice": {"speaker", "Output", 0}, "miccheck": {"mic", "Mic Check", 0},
	"uptime": {"hourglass", "Uptime", 0}, "clock": {"clock", "", 0}, "date": {"calendar", "", 0}, "week": {"calendar-days", "", 0},
	"idle": {"moon", "Idle", 0}, "reboot": {"refresh-cw", "Reboot", 0}, "powerplan": {"gauge", "Power Plan", 0},
	"hostname": {"monitor", "PC Name", 0}, "user": {"user", "User", 0}, "pluginload": {"activity", "Plugin Load", 2 * time.Second},
}

type sample struct {
	ok    bool
	num   bool    // numeric value for graph / levels
	val   float64 // numeric value
	max   float64 // graph / bar scale (0 = auto)
	value string
	ref   string // widest expected value (stable font size)
	sub   string
	lines []string
	lref  string
	label string // overrides the metric's default label
	icon  string
	off   bool
	level int     // forced level (e.g. VPN leak)
	two   bool    // two series (download/upload, read/write) for a two-color graph
	v1    float64 // first series (MB/s)
	v2    float64 // second series (MB/s)
}

// ---------- view ----------

func sysmonView(k *Key, now time.Time) render.View {
	if k.str("layout") == "dual" {
		return dualView(k, now)
	}
	metric := currentMetric(k, now)
	def := metrics[metric]
	iv := sampleInterval(k, metric)
	if metric == "miccheck" {
		iv = 200 * time.Millisecond
	}
	if !k.lastSample.IsZero() && now.Sub(k.lastSample) < iv && k.sampledMetric == metric {
		return k.sampled
	}

	s := sampleMetric(k, metric, now)
	if s.ok {
		k.lastSample, k.sampledMetric = now, metric
		if s.num {
			k.pushHist(metric, s.val, histLen(k, iv))
		}
		if s.two {
			k.pushHist(metric+":1", s.v1, histLen(k, iv))
			k.pushHist(metric+":2", s.v2, histLen(k, iv))
		}
	}

	label := def.label
	if s.label != "" {
		label = s.label
	}
	v := render.View{Icon: def.icon, Label: k.label(label), LabelTop: true, Value: s.value, ValueRef: s.ref,
		Sub: s.sub, Lines: s.lines, LineRef: s.lref, Off: s.off}
	if s.icon != "" {
		v.Icon = s.icon
	}
	if !s.ok && s.value == "" && len(s.lines) == 0 {
		v.Value = "…"
	}
	if h := k.hist[metric]; s.num && k.flag("graph") && len(h) > 1 {
		v.Graph = append([]float64(nil), h...)
		v.GraphMax = s.max
		if h1, h2 := k.hist[metric+":1"], k.hist[metric+":2"]; s.two && len(h1) > 1 && len(h2) > 1 {
			v.Graph = append([]float64(nil), h1...)
			v.Graph2 = append([]float64(nil), h2...)
			v.GraphMax = 0
		}
	}
	if s.ok && s.num {
		v.Level = levelFor(k, s.val)
	}
	if s.level > v.Level {
		v.Level = s.level
	}
	k.sampled = v
	return v
}

func dualView(k *Key, now time.Time) render.View {
	iv := time.Duration(math.Max(1, k.num("interval")) * float64(time.Second))
	if !k.lastSample.IsZero() && now.Sub(k.lastSample) < iv && k.sampledMetric == "dual" {
		return k.sampled
	}
	v := render.View{}
	for _, m := range []string{validMetric(k.str("metric")), validMetric(k.str("metric2"))} {
		s := sampleMetric(k, m, now)
		lbl := metrics[m].label
		if !dualOK[m] { // experimental layout: numeric sensors only
			v.Rows = append(v.Rows, render.Row{Label: lbl, Value: "n/a", Frac: -1})
			continue
		}
		if s.label != "" {
			lbl = s.label
		}
		val := s.value
		if val == "" && len(s.lines) > 0 {
			val = strings.ReplaceAll(s.lines[0], "\t", " ")
		}
		if !s.ok && val == "" {
			val = "…"
		}
		r := render.Row{Label: lbl, Value: val, Frac: -1}
		if s.num && s.ok {
			mx := s.max
			if mx <= 0 {
				k.pushHist(m, s.val, 60)
				for _, h := range k.hist[m] {
					mx = math.Max(mx, h*1.15)
				}
			}
			if mx > 0 {
				r.Frac = s.val / mx
			}
			r.Level = levelFor(k, s.val)
		}
		v.Rows = append(v.Rows, r)
	}
	k.lastSample, k.sampledMetric, k.sampled = now, "dual", v
	return v
}

// sensors with a number that fits a short value + bar (two-sensor layout)
var dualOK = map[string]bool{"cpu": true, "cpucore": true, "cpuclock": true, "ram": true, "ramused": true, "ramfree": true,
	"commit": true, "gpu": true, "vram": true, "diskfree": true, "diskact": true, "ping": true, "wifi": true,
	"battery": true, "volume": true, "pluginload": true}

func validMetric(m string) string {
	if m == "miclevel" {
		m = "miccheck"
	}
	if _, ok := metrics[m]; !ok {
		return "cpu"
	}
	return m
}

func currentMetric(k *Key, _ time.Time) string { return validMetric(k.str("metric")) }

func sampleInterval(k *Key, metric string) time.Duration {
	iv := time.Duration(math.Max(0.5, k.num("interval")) * float64(time.Second))
	if m := metrics[metric].minIv; iv < m {
		iv = m
	}
	return iv
}

func histLen(k *Key, iv time.Duration) int {
	n := int(k.num("graphSpan") * float64(time.Second) / float64(iv))
	return max(10, min(120, n))
}

func (k *Key) pushHist(metric string, v float64, n int) {
	if k.hist == nil {
		k.hist = map[string][]float64{}
	}
	h := append(k.hist[metric], v)
	if len(h) > n {
		h = h[len(h)-n:]
	}
	k.hist[metric] = h
}

func levelFor(k *Key, v float64) int {
	below := k.flag("warnBelow")
	hit := func(name string) bool {
		t, err := strconv.ParseFloat(strings.ReplaceAll(k.str(name), ",", "."), 64)
		if err != nil {
			return false
		}
		if below {
			return v < t
		}
		return v >= t
	}
	switch {
	case hit("critAt"):
		return 2
	case hit("warnAt"):
		return 1
	}
	return 0
}

// pressSysmon: start the mic check, otherwise refresh now.
func pressSysmon(k *Key) {
	now := time.Now()
	if k.str("layout") != "dual" && currentMetric(k, now) == "miccheck" {
		k.micUntil = now.Add(10 * time.Second)
		k.lastSample = time.Time{}
		return
	}
	k.lastSample = time.Time{}
	invalidateAll()
}

// ---------- sensors ----------

func pct(v float64) sample {
	v = math.Max(0, math.Min(100, v))
	return sample{ok: true, num: true, val: v, max: 100, value: fpct(v), ref: "100 %"}
}

const gib = 1024 * 1024 * 1024
const mib = 1024 * 1024 // rates are traced in MB/s for graph and color levels

func sampleMetric(k *Key, metric string, now time.Time) sample {
	switch metric {
	case "cpu":
		v, ok := pdh.Value(`\Processor Information(_Total)\% Processor Utility`, true)
		if !ok {
			v, ok = pdh.Value(`\Processor(_Total)\% Processor Time`, false)
		}
		if !ok {
			return sample{}
		}
		return pct(v)
	case "cpucore":
		items, ok := pdh.Array(`\Processor(*)\% Processor Time`, false)
		if !ok {
			return sample{}
		}
		m := 0.0
		for _, it := range items {
			if it.Name != "_Total" {
				m = math.Max(m, it.Value)
			}
		}
		return pct(m)
	case "cpuclock":
		perf, ok1 := pdh.Value(`\Processor Information(_Total)\% Processor Performance`, true)
		freq, ok2 := pdh.Value(`\Processor Information(_Total)\Processor Frequency`, true)
		if !ok1 || !ok2 {
			return sample{}
		}
		ghz := perf * freq / 100 / 1000
		return sample{ok: true, num: true, val: ghz, value: fnum(ghz, 2) + " GHz", ref: "8,88 GHz"}
	case "ram", "ramused", "ramfree", "commit":
		return ramSample(k, metric)
	case "gpu":
		v, ok := pdh.Sum(`\GPU Engine(*engtype_3D)\Utilization Percentage`)
		if !ok {
			return sample{value: "n/a"}
		}
		return pct(v)
	case "vram":
		v, ok := pdh.Sum(`\GPU Adapter Memory(*)\Dedicated Usage`)
		if !ok {
			return sample{value: "n/a"}
		}
		return sample{ok: true, num: true, val: v / gib, value: fnum(v/gib, 1) + " GB", ref: "88,8 GB"}
	case "top":
		return topSample(k)
	case "procs":
		items, ok := pdh.Array(`\Process(*)\ID Process`, true)
		if !ok {
			return sample{}
		}
		n := 0
		for _, it := range items {
			if it.Name != "_Total" && it.Name != "Idle" {
				n++
			}
		}
		return sample{ok: true, num: true, val: float64(n), value: strconv.Itoa(n), ref: "8888"}
	case "diskfree":
		return diskFreeSample(k)
	case "diskact":
		d := driveOf(k)
		idle, ok := pdh.Value(`\LogicalDisk(`+d+`)\% Idle Time`, false)
		if !ok {
			return sample{label: d + T(" Activity")}
		}
		s := pct(100 - idle)
		s.label = d + T(" Activity")
		return s
	case "diskio":
		d := driveOf(k)
		r, ok1 := pdh.Value(`\LogicalDisk(`+d+`)\Disk Read Bytes/sec`, true)
		w, ok2 := pdh.Value(`\LogicalDisk(`+d+`)\Disk Write Bytes/sec`, true)
		if !ok1 || !ok2 {
			return sample{label: d}
		}
		return rwSample(k, k.str("ioMode"), r, w, d+T(" Read"), d+T(" Write"), d+T(" Read+Write"), [2]string{T("Read"), T("Write")}, [2]string{"R", "W"})
	case "netspeed":
		path := `\Network Interface(*)\Bytes %s/sec`
		if a := k.str("netAdapter"); a != "" {
			path = `\Network Interface(` + a + `)\Bytes %s/sec`
		}
		down, ok1 := pdh.Sum(fmt.Sprintf(path, "Received"))
		up, ok2 := pdh.Sum(fmt.Sprintf(path, "Sent"))
		if !ok1 || !ok2 {
			return sample{}
		}
		return rwSample(k, k.str("netMode"), down, up, "Download", "Upload", "Network", [2]string{"↓", "↑"}, [2]string{"↓", "↑"})
	case "nettotal":
		path := `\Network Interface(*)\Bytes %s/sec`
		if a := k.str("netAdapter"); a != "" {
			path = `\Network Interface(` + a + `)\Bytes %s/sec`
		}
		down, ok1 := pdh.RawSum(fmt.Sprintf(path, "Received"))
		up, ok2 := pdh.RawSum(fmt.Sprintf(path, "Sent"))
		if !ok1 || !ok2 {
			return sample{}
		}
		switch k.str("netMode") {
		case "down":
			return sample{ok: true, value: fbytes(float64(down)), ref: "888,8 GB", label: "↓ since start"}
		case "up":
			return sample{ok: true, value: fbytes(float64(up)), ref: "888,8 GB", label: "↑ since start"}
		}
		return sample{ok: true, lines: []string{"↓\t" + fbytes(float64(down)), "↑\t" + fbytes(float64(up))}, lref: "↓\t888,8 GB", label: "Traffic since start"}
	case "recycle":
		s, ok := recycleStatus()
		if !ok {
			return sample{}
		}
		if s == 0 {
			return sample{ok: true, value: "empty", ref: "888,8 GB"}
		}
		return sample{ok: true, num: true, val: float64(s) / gib, value: fbytes(float64(s)), ref: "888,8 GB"}
	case "ping":
		return pingSample(k)
	case "online":
		v, _, ok := cached("online", 3*time.Second, func() (any, error) {
			var lvl int32
			com.Do(func() { lvl = connectivity() })
			return lvl, nil
		})
		if !ok {
			return sample{}
		}
		ref := "Local only"
		switch v.(int32) {
		case 3:
			return sample{ok: true, value: "Online", ref: ref}
		case 2:
			return sample{ok: true, value: "Limited", off: true, ref: ref}
		case 1:
			return sample{ok: true, value: "Local only", off: true, ref: ref}
		}
		return sample{ok: true, value: "Offline", off: true, ref: ref}
	case "localip":
		return textSample(cached("localip", 10*time.Second, func() (any, error) { return localIP() }))
	case "publicip":
		s := textSample(cached("publicip", 10*time.Minute, func() (any, error) { return publicIP() }))
		s.ref = "888.888.888.888"
		return s
	case "wifi":
		v, err, ok := cached("wifi", 3*time.Second, func() (any, error) { return wifiSignal() })
		if err != nil {
			return sample{ok: true, value: "—", sub: err.Error(), icon: "wifi-off", off: true}
		}
		if !ok {
			return sample{}
		}
		return pct(float64(v.(int)))
	case "vpnstatus":
		return vpnSample(k)
	case "battery", "batterystate", "batterytime":
		return batterySample(metric)
	case "volume":
		v, ok := volumeState()
		if !ok {
			return sample{}
		}
		s := pct(v * 100)
		if m, ok := muteState(eRender); ok && m {
			s.value, s.icon = "Muted", "volume-x"
		}
		return s
	case "outdevice":
		v, err, ok := cached("outdevice", 3*time.Second, func() (any, error) {
			var n string
			var err error
			com.Do(func() { n, err = deviceName(eRender) })
			return n, err
		})
		if !ok {
			if err != nil {
				return sample{ok: true, value: "—"}
			}
			return sample{}
		}
		return sample{ok: true, lines: wrap(v.(string), 15, 3)}
	case "miccheck":
		return micSample(k, now)
	case "uptime":
		return sample{ok: true, value: fdur(uptime().Seconds()), ref: "88 d 88 h"}
	case "clock", "date", "week":
		return timeSample(k, metric)
	case "idle":
		d := idleTime().Seconds()
		return sample{ok: true, num: true, val: d / 60, value: fdur(d), ref: "88:88 h"}
	case "reboot":
		v, _, ok := cached("reboot", time.Minute, func() (any, error) { return rebootPending(), nil })
		if !ok {
			return sample{}
		}
		if v.(bool) {
			return sample{ok: true, value: "required", level: 1, ref: "not required"}
		}
		return sample{ok: true, value: "not required", off: true, ref: "not required"}
	case "powerplan":
		pi, ok := planStatus()
		if !ok {
			return sample{}
		}
		return sample{ok: true, lines: wrap(pi.name, 15, 3)}
	case "hostname":
		return sample{ok: true, value: os.Getenv("COMPUTERNAME")}
	case "user":
		return sample{ok: true, value: os.Getenv("USERNAME")}
	case "pluginload":
		return loadSample(k)
	}
	return sample{value: "?"}
}

func ramSample(k *Key, metric string) sample {
	m := memory()
	total := float64(m.TotalPhys) / gib
	used := float64(m.TotalPhys-m.AvailPhys) / gib
	detail := fnum(used, 1) + " / " + fnum(total, 0) + " GB"
	switch metric {
	case "ramused":
		return sample{ok: true, num: true, val: used, max: total, value: fnum(used, 1) + " GB", ref: "888,8 GB", sub: tr("of %s GB", "von %s GB", fnum(total, 0))}
	case "ramfree":
		free := float64(m.AvailPhys) / gib
		return sample{ok: true, num: true, val: free, max: total, value: fnum(free, 1) + " GB", ref: "888,8 GB", sub: tr("of %s GB", "von %s GB", fnum(total, 0))}
	case "commit":
		if m.TotalPageFile == 0 {
			return sample{}
		}
		cu, ct := float64(m.TotalPageFile-m.AvailPageFile)/gib, float64(m.TotalPageFile)/gib
		s := pct(cu / ct * 100)
		s.sub = fnum(cu, 1) + " / " + fnum(ct, 0) + " GB"
		return s
	}
	if k.str("ramUnit") == "gb" {
		return sample{ok: true, num: true, val: used, max: total, value: fnum(used, 1) + " GB", ref: "888,8 GB", sub: detail}
	}
	s := pct(used / total * 100)
	s.sub = detail
	return s
}

func diskFreeSample(k *Key) sample {
	d := driveOf(k)
	free, total, err := diskFree(d + `\`)
	if err != nil || total == 0 {
		return sample{value: "—", label: d}
	}
	used := total - free
	of := tr("of %s", "von %s", fbytes(float64(total)))
	switch k.str("diskValue") {
	case "used":
		return sample{ok: true, num: true, val: float64(used) / gib, max: float64(total) / gib, value: fbytes(float64(used)), ref: "888,8 GB", sub: of, label: d + T(" used")}
	case "pctfree":
		s := pct(float64(free) / float64(total) * 100)
		s.label, s.sub = d+T(" free"), of
		return s
	case "pctused":
		s := pct(float64(used) / float64(total) * 100)
		s.label, s.sub = d+T(" used"), of
		return s
	}
	return sample{ok: true, num: true, val: float64(free) / gib, max: float64(total) / gib, value: fbytes(float64(free)), ref: "888,8 GB", sub: of, label: d + T(" free")}
}

func driveOf(k *Key) string {
	d := strings.ToUpper(strings.TrimSuffix(k.str("drive"), `\`))
	if len(d) != 2 || d[1] != ':' {
		d = "C:"
	}
	return d
}

// fmtRate formats bytes/s with a fixed or automatic unit.
func fmtRate(k *Key, bps float64) (string, string) {
	dec := int(k.num("rateDec"))
	units := map[string]float64{"KB": 1024, "MB": 1024 * 1024, "GB": 1024 * 1024 * 1024}
	if u := k.str("rateUnit"); units[u] > 0 {
		return fnum(bps/units[u], dec) + " " + u + "/s", fnum(8888, dec) + " " + u + "/s"
	}
	names := []string{"B", "KB", "MB", "GB"}
	i := 0
	for bps >= 1000 && i < len(names)-1 {
		bps /= 1024
		i++
	}
	d := dec
	if i == 0 {
		d = 0
	}
	return fnum(bps, d) + " " + names[i] + "/s", fnum(888.8, dec) + " MB/s"
}

func rwSample(k *Key, mode string, a, b float64, la, lb, lboth string, words, short [2]string) sample {
	fa, ref := fmtRate(k, a)
	fb, _ := fmtRate(k, b)
	switch mode {
	case "read", "down":
		return sample{ok: true, num: true, val: a / mib, value: fa, ref: ref, label: la}
	case "write", "up":
		return sample{ok: true, num: true, val: b / mib, value: fb, ref: ref, label: lb}
	}
	pre := words
	if !k.flag("showArrows") {
		pre = [2]string{"", ""}
	}
	if k.str("rateLayout") == "single" {
		sa, sb := short[0], short[1]
		if !k.flag("showArrows") {
			sa, sb = "", ""
		}
		va, vb := strings.TrimSuffix(fa, "/s"), strings.TrimSuffix(fb, "/s")
		return sample{ok: true, num: true, val: (a + b) / mib, two: true, v1: a / mib, v2: b / mib, value: sa + va + "  " + sb + vb, ref: sa + "888,8 MB  " + sb + "888,8 MB", label: lboth}
	}
	line := func(p, v string) string {
		if p == "" {
			return v
		}
		return p + "\t" + v
	}
	lref := line(pre[1], ref)
	return sample{ok: true, num: true, val: (a + b) / mib, two: true, v1: a / mib, v2: b / mib, lines: []string{line(pre[0], fa), line(pre[1], fb)}, lref: lref, label: lboth}
}

func textSample(v any, err error, ok bool) sample {
	if !ok {
		if err != nil {
			return sample{ok: true, value: "—", sub: err.Error(), off: true}
		}
		return sample{}
	}
	return sample{ok: true, value: v.(string)}
}

func batterySample(metric string) sample {
	p := power()
	if p.Flag == 128 || p.Flag == 255 {
		return sample{ok: true, value: "no battery", off: true}
	}
	charging := p.Flag&8 != 0
	onAC := p.ACLine == 1
	switch metric {
	case "batterystate":
		switch {
		case charging:
			return sample{ok: true, value: "Charging", sub: fpct(float64(p.Percent)), icon: "battery-charging", ref: "Charging"}
		case onAC:
			return sample{ok: true, value: "On AC", sub: fpct(float64(p.Percent)), icon: "battery-charging", ref: "Charging"}
		}
		return sample{ok: true, value: "Battery", sub: fpct(float64(p.Percent)), icon: "battery", ref: "Charging"}
	case "batterytime":
		if onAC {
			return sample{ok: true, value: "AC", sub: map[bool]string{true: "charging", false: ""}[charging], ref: "88:88 h"}
		}
		if p.LifeTime == 0xFFFFFFFF {
			return sample{ok: true, value: "…", sub: "calculating", ref: "88:88 h"}
		}
		return sample{ok: true, num: true, val: float64(p.LifeTime) / 60, value: fdur(float64(p.LifeTime)), ref: "88:88 h"}
	}
	if p.Percent > 100 {
		return sample{ok: true, value: "?"}
	}
	s := pct(float64(p.Percent))
	if charging {
		s.icon, s.sub = "battery-charging", "charging"
	}
	return s
}

func topSample(k *Key) sample {
	byRAM := k.str("topBy") == "ram"
	path := `\Process(*)\% Processor Time`
	if byRAM {
		path = `\Process(*)\Working Set - Private`
	}
	g, ok := pdh.Grouped(path)
	if !ok || len(g) == 0 {
		return sample{label: "Top"}
	}
	type e struct {
		n string
		v float64
	}
	list := make([]e, 0, len(g))
	cpus := float64(runtime.NumCPU())
	for n, v := range g {
		if !byRAM {
			v /= cpus
		}
		list = append(list, e{n, v})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].v > list[j].v })
	dec := int(k.num("topDec"))
	fmtV := func(v float64) string {
		if byRAM {
			return fbytes(v)
		}
		return fnum(v, dec) + "%"
	}
	ref := map[bool]string{true: "888 MB", false: fnum(100, dec) + "%"}[byRAM]
	what := map[bool]string{true: "RAM", false: "CPU"}[byRAM]
	nameLen := int(math.Max(4, k.num("nameLen")))
	if k.str("topMode") == "list" {
		n := int(math.Max(1, math.Min(4, k.num("listCount"))))
		showN, showV := k.flag("showName"), k.flag("showTopVal")
		lines := []string{}
		for i := 0; i < n && i < len(list); i++ {
			name := short(list[i].n, nameLen)
			switch {
			case showN && showV:
				lines = append(lines, name+"\t"+fmtV(list[i].v))
			case showV:
				lines = append(lines, fmtV(list[i].v))
			default:
				lines = append(lines, name)
			}
		}
		lref := strings.Repeat("n", nameLen) + "\t" + ref
		return sample{ok: true, lines: lines, lref: lref, label: "Top " + what}
	}
	r := int(math.Max(1, math.Min(4, k.num("rank"))))
	if r > len(list) {
		return sample{ok: true, value: "—", label: fmt.Sprintf("#%d %s", r, what)}
	}
	it := list[r-1]
	val := it.v
	if byRAM {
		val /= gib
	}
	return sample{ok: true, num: true, val: val, value: fmtV(it.v), ref: ref, sub: short(it.n, nameLen), label: fmt.Sprintf("#%d %s", r, what)}
}

// ---------- ping with jitter / loss ----------

type pingStats struct {
	mu   sync.Mutex
	rtts []float64 // -1 = lost
}

var pings sync.Map

func pingSample(k *Key) sample {
	host := k.str("host")
	iv := time.Duration(math.Max(1, k.num("interval"))*1000) * time.Millisecond
	st, _ := pings.LoadOrStore(host, &pingStats{})
	ps := st.(*pingStats)
	v, err, ok := cached("ping:"+host, iv, func() (any, error) {
		d, err := ping(host)
		ps.mu.Lock()
		r := -1.0
		if err == nil {
			r = float64(d.Milliseconds())
		}
		ps.rtts = append(ps.rtts, r)
		if len(ps.rtts) > 20 {
			ps.rtts = ps.rtts[1:]
		}
		ps.mu.Unlock()
		return d, err
	})
	lbl := "Ping " + host
	// statistics
	ps.mu.Lock()
	var lost, n int
	var jit, prev float64
	jn := 0
	for i, r := range ps.rtts {
		n++
		if r < 0 {
			lost++
			continue
		}
		if i > 0 && prev >= 0 {
			jit += math.Abs(r - prev)
			jn++
		}
		prev = r
	}
	ps.mu.Unlock()
	detail := []string{}
	pd := k.str("pingDetail")
	if (pd == "jitter" || pd == "both") && jn > 0 {
		detail = append(detail, "± "+fnum(jit/float64(jn), 0)+" ms")
	}
	if (pd == "loss" || pd == "both") && n > 0 {
		detail = append(detail, fnum(float64(lost)/float64(n)*100, 0)+"% "+T("loss"))
	}
	sub := strings.Join(detail, " · ")
	if err != nil {
		return sample{ok: ok, value: "—", sub: sub, label: lbl, off: true, ref: "888 ms"}
	}
	if !ok {
		return sample{label: lbl}
	}
	ms := float64(v.(time.Duration).Milliseconds())
	return sample{ok: true, num: true, val: ms, value: fnum(ms, 0) + " ms", ref: "888 ms", sub: sub, label: lbl}
}

// ---------- VPN status via route ----------

func vpnSample(k *Key) sample {
	v, err, ok := cached("vpnroute", 2*time.Second, func() (any, error) { return defaultRoute() })
	if !ok {
		if err != nil {
			return sample{ok: true, value: "—", sub: err.Error(), icon: "shield-off", off: true}
		}
		return sample{}
	}
	r := v.(routeInfo)
	home := strings.TrimSpace(k.str("homeIP"))
	pub := ""
	if home != "" {
		if p, _, ok := cached("publicip-vpn", 2*time.Minute, func() (any, error) { return publicIP() }); ok {
			pub = p.(string)
		}
	}
	ref := "Other IP"
	if r.vpn {
		s := sample{ok: true, value: "VPN on", sub: r.name, icon: "shield-check", ref: ref}
		if home != "" && pub == home {
			s.value, s.icon, s.level, s.sub = "IP leak?", "shield-off", 2, pub
		}
		return s
	}
	if home != "" && pub != "" && pub != home {
		return sample{ok: true, value: "Other IP", sub: pub, icon: "shield", level: 1, ref: ref}
	}
	return sample{ok: true, value: "Own IP", sub: r.name, icon: "shield-off", off: true, ref: ref}
}

// ---------- plugin / OpenDeck load ----------

var loadPrev = map[string]struct {
	at  time.Time
	cpu map[uint32]time.Duration
}{}

func loadSample(k *Key) sample {
	mode := k.str("loadOf")
	pids := []uint32{uint32(os.Getpid())}
	label := "Plugin"
	if mode == "total" {
		pids, label = openDeckTree(), "OpenDeck"
	}
	now := time.Now()
	prev := loadPrev[mode]
	cur := map[uint32]time.Duration{}
	var used time.Duration
	var priv uint64
	for _, pid := range pids {
		u, ok := procInfo(pid)
		if !ok {
			continue
		}
		cur[pid] = u.cpu
		priv += u.priv
		if p, ok := prev.cpu[pid]; ok && u.cpu >= p {
			used += u.cpu - p
		}
	}
	first := prev.at.IsZero()
	loadPrev[mode] = struct {
		at  time.Time
		cpu map[uint32]time.Duration
	}{now, cur}
	if first {
		return sample{label: label}
	}
	p := float64(used) / float64(now.Sub(prev.at)) / float64(runtime.NumCPU()) * 100
	sub := "RAM " + fbytes(float64(priv))
	if mode == "total" {
		sub += tr(" · %d proc.", " · %d Proz.", len(cur))
	}
	return sample{ok: true, num: true, val: p, value: fnum(p, 1) + " %", ref: "88,8 %", sub: sub, label: label}
}

// ---------- mic check ----------

func micSample(k *Key, now time.Time) sample {
	if now.After(k.micUntil) {
		if !k.micUntil.IsZero() {
			k.micUntil = time.Time{}
			micMaybeClose()
		}
		return sample{ok: true, value: "Press", ref: "Press", sub: T("10 s test")}
	}
	var lvl float64
	var err error
	com.Do(func() { lvl, err = micLevel() })
	left := fmt.Sprintf("%d s", int(time.Until(k.micUntil).Seconds()+0.99))
	if err != nil {
		return sample{ok: true, value: "—", sub: T(err.Error())}
	}
	p := 0.0
	if lvl > 0 {
		p = math.Max(0, 100+20*math.Log10(lvl)*2.5) // −40 dBFS … 0 dBFS → 0 … 100 %
	}
	s := pct(p)
	s.sub = left
	return s
}

func micActive() bool {
	for _, o := range keys {
		if o.action == "sysmon" && time.Now().Before(o.micUntil) {
			return true
		}
	}
	return false
}

// ---------- clock / date / week ----------

func timeSample(k *Key, metric string) sample {
	t := time.Now()
	lbl := ""
	if tz := k.str("tz"); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			t = t.In(loc)
			lbl = strings.ReplaceAll(tz[strings.LastIndex(tz, "/")+1:], "_", " ")
		}
	}
	vf, df := k.str("fmt"), k.str("fmtDetail")
	if vf == "" {
		vf = defaultTimeFmt(metric, false)
	}
	if df == "" {
		df = defaultTimeFmt(metric, true)
	}
	if metric == "week" && lbl == "" {
		lbl = T("Calendar Week")
	}
	val := formatTime(t, vf)
	// reference with the widest digits/names so the size stays stable
	ref := formatTime(time.Date(2026, 9, 28, 23, 58, 58, 0, time.UTC), vf)
	return sample{ok: true, value: val, ref: ref, sub: formatTime(t, df), label: lbl}
}

func defaultTimeFmt(metric string, detail bool) string {
	switch metric {
	case "date":
		if detail {
			return "dddd yyyy"
		}
		if isDE() {
			return "dd.MM."
		}
		return "MMM d"
	case "week":
		if detail {
			if isDE() {
				return "dd.MM.yyyy"
			}
			return "MMM d, yyyy"
		}
		return "'" + T("Wk") + "' ww"
	}
	if detail {
		if isDE() {
			return "ddd dd.MM."
		}
		return "ddd MMM d"
	}
	return "HH:mm"
}

var monthsEN = []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}
var monthsDE = []string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}

// formatTime understands HH H hh h mm m ss s tt dddd ddd dd d MMMM MMM MM M yyyy yy ww and 'literal text'.
func formatTime(t time.Time, pattern string) string {
	months := monthsEN
	if isDE() {
		months = monthsDE
	}
	_, week := t.ISOWeek()
	h12 := t.Hour() % 12
	if h12 == 0 {
		h12 = 12
	}
	ampm := "AM"
	if t.Hour() >= 12 {
		ampm = "PM"
	}
	tokens := []struct {
		tok string
		val func() string
	}{
		{"yyyy", func() string { return strconv.Itoa(t.Year()) }},
		{"yy", func() string { return fmt.Sprintf("%02d", t.Year()%100) }},
		{"MMMM", func() string { return months[t.Month()-1] }},
		{"MMM", func() string { return string([]rune(months[t.Month()-1])[:3]) }},
		{"MM", func() string { return fmt.Sprintf("%02d", int(t.Month())) }},
		{"M", func() string { return strconv.Itoa(int(t.Month())) }},
		{"dddd", func() string { return weekdayLong(t) }},
		{"ddd", func() string { return weekday(t) }},
		{"dd", func() string { return fmt.Sprintf("%02d", t.Day()) }},
		{"d", func() string { return strconv.Itoa(t.Day()) }},
		{"HH", func() string { return fmt.Sprintf("%02d", t.Hour()) }},
		{"H", func() string { return strconv.Itoa(t.Hour()) }},
		{"hh", func() string { return fmt.Sprintf("%02d", h12) }},
		{"h", func() string { return strconv.Itoa(h12) }},
		{"mm", func() string { return fmt.Sprintf("%02d", t.Minute()) }},
		{"m", func() string { return strconv.Itoa(t.Minute()) }},
		{"ss", func() string { return fmt.Sprintf("%02d", t.Second()) }},
		{"s", func() string { return strconv.Itoa(t.Second()) }},
		{"tt", func() string { return ampm }},
		{"ww", func() string { return fmt.Sprintf("%02d", week) }},
		{"w", func() string { return strconv.Itoa(week) }},
	}
	var b strings.Builder
	r := []rune(pattern)
	for i := 0; i < len(r); {
		if r[i] == '\'' {
			j := i + 1
			for j < len(r) && r[j] != '\'' {
				j++
			}
			b.WriteString(string(r[i+1 : j]))
			i = j + 1
			continue
		}
		matched := false
		for _, tk := range tokens {
			n := len([]rune(tk.tok))
			if i+n <= len(r) && string(r[i:i+n]) == tk.tok {
				b.WriteString(tk.val())
				i += n
				matched = true
				break
			}
		}
		if !matched {
			b.WriteRune(r[i])
			i++
		}
	}
	return b.String()
}

// ---------- helpers ----------

func short(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// wrap splits text into at most maxLines lines of about width characters.
func wrap(s string, width, maxLines int) []string {
	var lines []string
	cur := ""
	for _, w := range strings.Fields(s) {
		if cur != "" && len([]rune(cur))+1+len([]rune(w)) > width {
			lines = append(lines, cur)
			cur = w
		} else if cur == "" {
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[maxLines-1] += "…"
	}
	if len(lines) == 0 {
		lines = []string{"—"}
	}
	return lines
}
