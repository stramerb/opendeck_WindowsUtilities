//go:build windows

package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stramerb/opendeck_winutils/internal/render"
	"golang.org/x/sys/windows"
)

const holdTime = 800 * time.Millisecond

// actions whose press can require a confirmation
var confirmable = map[string]bool{"shutdown": true, "restart": true, "advancedrestart": true, "logoff": true, "killwindow": true, "recyclebin": true}

// ---------- global state ----------

var awake struct {
	on      bool
	until   time.Time
	display bool
}

func setAwake(on bool, until time.Time, display bool) {
	awake.on, awake.until, awake.display = on, until, display
	var f uint32
	if on {
		f = esSystemRequired
		if display {
			f |= esDisplayRequired
		}
	}
	awakeCh <- f
}

func shutdownCleanup() {
	setAwake(false, time.Time{}, false)
	com.Do(micClose)
}

// ---------- lifecycle ----------

func onAppear(k *Key) {
	if k.action == "micmute" && k.str("micMode") == "ptt" {
		com.Do(func() { setMute(eCapture, true) })
	}
}

func onDisappear(k *Key) {
	micMaybeClose()
}

// micMaybeClose releases the microphone stream when no mic-level key is left.
func micMaybeClose() {
	if !micActive() {
		com.Do(micClose)
	}
}

func onSettings(k *Key, old map[string]any) {
	for _, n := range []string{"metric", "drive", "ioMode", "netMode", "host", "topBy", "rank", "topMode", "listCount", "diskUnit", "tz"} {
		if fmt.Sprint(old[n]) != fmt.Sprint(k.settings[n]) {
			k.hist, k.lastSample = nil, time.Time{}
			break
		}
	}
	if k.action == "micmute" && k.str("micMode") == "ptt" {
		com.Do(func() { setMute(eCapture, true) })
	}
	if k.action == "sysmon" {
		micMaybeClose()
	}
}

// ---------- input ----------

const longPressTime = 600 * time.Millisecond

// secondary returns what a long press opens for this key ("" = no long press).
func secondary(k *Key) string {
	if k.str("longPress") == "off" {
		return ""
	}
	if confirmable[k.action] && k.str("confirm") == "hold" {
		return ""
	}
	switch k.action {
	case "speakermute":
		return "ms-settings:sound"
	case "micmute":
		if k.str("micMode") == "ptt" {
			return ""
		}
		return "ms-settings:sound"
	case "bluetooth":
		return "ms-settings:bluetooth"
	case "wifi":
		return "ms-settings:network-wifi"
	case "hotspot":
		return "ms-settings:network-mobilehotspot"
	case "vpn":
		return "ms-settings:network-vpn"
	case "keepawake", "powerplan":
		return "ms-settings:powersleep"
	case "flushdns":
		return "ms-settings:network-status"
	case "recyclebin":
		return "shell:RecycleBinFolder"
	case "clipboard":
		return "ms-settings:clipboard"
	case "screenshot":
		return filepath.Join(os.Getenv("USERPROFILE"), "Pictures", "Screenshots")
	case "lockkeys":
		return "ms-settings:typing"
	case "sysmon":
		if k.str("layout") == "dual" {
			return "taskmgr.exe"
		}
		switch currentMetric(k, time.Now()) {
		case "netspeed", "nettotal", "ping", "online", "localip", "publicip":
			return "ms-settings:network-status"
		case "wifi":
			return "ms-settings:network-wifi"
		case "vpnstatus":
			return "ms-settings:network-vpn"
		case "battery", "batterystate", "batterytime", "powerplan":
			return "ms-settings:powersleep"
		case "volume", "outdevice", "miccheck":
			return "ms-settings:sound"
		case "clock", "date", "week":
			return "ms-settings:dateandtime"
		case "uptime", "idle", "hostname", "user":
			return "ms-settings:about"
		case "reboot":
			return "ms-settings:windowsupdate"
		case "recycle":
			return "shell:RecycleBinFolder"
		}
		return "taskmgr.exe"
	}
	return ""
}

func keyDown(k *Key) {
	now := time.Now()
	k.pressed, k.pressedAt, k.holdFired = true, now, false
	if secondary(k) != "" && !(k.action == "micmute" && k.str("micMode") == "ptt") {
		k.lpPending = true // decided on key up or after longPressTime
		return
	}
	press(k, now)
}

// press is the normal (short) press.
func press(k *Key, now time.Time) {
	switch k.action {
	case "volume":
		doVolume(k)
		k.repeatAt = now.Add(400 * time.Millisecond)
		return
	case "micmute":
		if k.str("micMode") == "ptt" {
			com.Do(func() { setMute(eCapture, false) })
			invalidate("mute1")
			return
		}
	}
	if confirmable[k.action] {
		switch k.str("confirm") {
		case "hold":
			return // fired from tickKey
		case "double":
			if now.Before(k.confirmUntil) {
				k.confirmUntil = time.Time{}
				break
			}
			k.confirmUntil = now.Add(2500 * time.Millisecond)
			return
		}
	}
	run(k)
}

func keyUpEv(k *Key) {
	k.pressed = false
	if k.lpPending {
		k.lpPending = false
		press(k, time.Now())
		return
	}
	if k.action == "micmute" && k.str("micMode") == "ptt" {
		com.Do(func() { setMute(eCapture, true) })
		invalidate("mute1")
		return
	}
	if confirmable[k.action] && k.str("confirm") == "hold" && !k.holdFired {
		flash(k, "Hold!", false)
	}
}

func tickKey(k *Key, now time.Time) {
	if !k.pressed {
		return
	}
	if k.lpPending && now.Sub(k.pressedAt) >= longPressTime {
		k.lpPending = false
		k.holdFired = true
		target := secondary(k)
		bg(k, func() error { return shellOpen(target, "") })
		return
	}
	if confirmable[k.action] && k.str("confirm") == "hold" && !k.holdFired && now.Sub(k.pressedAt) >= holdTime {
		k.holdFired = true
		run(k)
	}
	if k.action == "volume" && k.str("volMode") != "set" && now.After(k.repeatAt) {
		doVolume(k)
		k.repeatAt = now.Add(120 * time.Millisecond)
	}
}

func tickGlobal(now time.Time) {
	if awake.on && !awake.until.IsZero() && now.After(awake.until) {
		setAwake(false, time.Time{}, false)
	}
	if !state.TimerEnd.IsZero() && now.After(state.TimerEnd.Add(5*time.Second)) {
		state.TimerEnd = time.Time{}
		saveState()
	}
}

// ---------- executing actions ----------

// bg runs f in the background and reports success/failure on the key.
func bg(k *Key, f func() error) {
	go func() { done(k, f()) }()
}

func run(k *Key) {
	switch k.action {
	case "shutdown":
		bg(k, func() error { return shutdownCmd("/s", "/t", "0") })
	case "restart":
		bg(k, func() error { return shutdownCmd("/r", "/t", "0") })
	case "advancedrestart":
		bg(k, func() error { return shutdownCmd("/r", "/o", "/t", "0") })
	case "logoff":
		bg(k, logoff)
	case "lock":
		bg(k, lockWorkstation)
	case "shutdowntimer":
		runTimer(k)
	case "powerplan":
		bg(k, func() error { return runPowerPlan(k.str("planMode"), k.str("plan")) })
	case "keepawake":
		if awake.on {
			setAwake(false, time.Time{}, false)
		} else {
			var until time.Time
			if m := k.num("autoOffMin"); m > 0 {
				until = time.Now().Add(time.Duration(m) * time.Minute)
			}
			setAwake(true, until, k.flag("keepDisplay"))
		}
	case "speakermute":
		toggleMute(k, eRender, "mute0")
	case "micmute":
		toggleMute(k, eCapture, "mute1")
	case "media":
		vk := map[string]byte{"playpause": vkMediaPlay, "next": vkMediaNext, "prev": vkMediaPrev, "stop": vkMediaStop}[k.str("mediaFn")]
		if vk == 0 {
			vk = vkMediaPlay
		}
		pressKey(vk, true)
	case "bluetooth":
		toggleRadio(k, radioBluetooth, "radio3")
	case "wifi":
		toggleRadio(k, radioWiFi, "radio1")
	case "hotspot":
		bg(k, func() error {
			var st int32
			var err error
			com.Do(func() { st, _, err = hotspotState() })
			if err != nil {
				return err
			}
			comSlow.Do(func() { err = setHotspot(st != 1) })
			invalidate("hotspot")
			return err
		})
	case "flushdns":
		bg(k, func() error {
			out, err := runHidden(15*time.Second, system32("ipconfig.exe"), "/flushdns")
			if err != nil {
				return fmt.Errorf("%v %s", err, strings.TrimSpace(out))
			}
			return nil
		})
	case "vpn":
		name := k.str("vpnName")
		if name == "" {
			flash(k, "Select VPN", true)
			return
		}
		connected := vpnConnected(name)
		flash(k, map[bool]string{true: "Disconnecting…", false: "Connecting…"}[connected], false)
		bg(k, func() error {
			err := vpnConnect(name, !connected)
			invalidate("adapters")
			return err
		})
	case "recyclebin":
		bg(k, func() error { err := emptyRecycleBin(); invalidate("recycle"); return err })
	case "clipboard":
		bg(k, func() error {
			err := clearClipboard()
			com.Do(func() { clearClipboardHistory() }) // history may be disabled → ignore
			return err
		})
	case "screenshot":
		switch k.str("shotMode") {
		case "full":
			keyCombo(vkLWin, vkSnapshot)
		case "window":
			keyCombo(vkMenu, vkSnapshot)
		default:
			bg(k, func() error { return shellOpen("ms-screenclip:", "") })
		}
	case "taskmanager":
		bg(k, func() error { return shellOpen("taskmgr.exe", "") })
	case "restartexplorer":
		bg(k, restartExplorer)
	case "killwindow":
		bg(k, func() error {
			name, err := killForeground()
			if err != nil && name != "" {
				return fmt.Errorf("%s: %v", strings.TrimSuffix(name, ".exe"), err)
			}
			return err
		})
	case "settings":
		bg(k, func() error { return shellOpen("ms-settings:"+k.str("page"), "") })
	case "ejectdrive":
		d := strings.TrimSuffix(k.str("drive"), `\`)
		if len(d) != 2 || d[1] != ':' {
			flash(k, "Select drive", true)
			return
		}
		bg(k, func() error { return ejectDrive(d) })
	case "lockkeys":
		vk, ext := lockKeyVK(k.str("lockKey"))
		pressKey(vk, ext)
	case "sysmon":
		pressSysmon(k)
	}
}

func lockKeyVK(name string) (byte, bool) {
	switch name {
	case "num":
		return vkNumLock, true
	case "scroll":
		return vkScroll, false
	}
	return vkCapital, false
}

func toggleMute(k *Key, flow int, cacheKey string) {
	bg(k, func() error {
		var err error
		com.Do(func() {
			var m bool
			if m, err = getMute(flow); err == nil {
				err = setMute(flow, !m)
			}
		})
		invalidate(cacheKey)
		return err
	})
}

func toggleRadio(k *Key, kind int32, cacheKey string) {
	bg(k, func() error {
		var on bool
		var err error
		comSlow.Do(func() {
			if on, err = radioIsOn(kind); err == nil {
				err = setRadio(kind, !on)
			}
		})
		invalidate(cacheKey)
		return err
	})
}

func doVolume(k *Key) {
	mode, step := k.str("volMode"), k.num("volStep")/100
	com.Do(func() {
		v, err := getVolume()
		if err != nil {
			return
		}
		switch mode {
		case "down":
			v -= step
		case "set":
			v = k.num("volTarget") / 100
		default:
			v += step
			if m, _ := getMute(eRender); m {
				setMute(eRender, false)
			}
		}
		v = math.Round(v*100) / 100
		setVolume(v)
	})
	invalidate("volume")
	invalidate("mute0")
}

// timerSeconds: "in X minutes" or "at HH:MM" (next occurrence).
func timerSeconds(k *Key) (int, bool) {
	if k.str("timerMode") == "at" {
		t, err := time.ParseInLocation("15:04", strings.TrimSpace(k.str("timeAt")), time.Local)
		if err != nil {
			return 0, false
		}
		now := time.Now()
		at := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, time.Local)
		if !at.After(now.Add(30 * time.Second)) {
			at = at.AddDate(0, 0, 1)
		}
		return int(time.Until(at).Seconds()), true
	}
	min := k.num("minutes")
	if min <= 0 || min > 60*24*30 {
		return 0, false
	}
	return int(min * 60), true
}

func runTimer(k *Key) {
	if !state.TimerEnd.IsZero() {
		bg(k, func() error {
			err := shutdownCmd("/a")
			post(func() { state.TimerEnd = time.Time{}; saveState() })
			return err
		})
		return
	}
	secs, ok := timerSeconds(k)
	if !ok {
		flash(k, map[bool]string{true: "Check time", false: "Check minutes"}[k.str("timerMode") == "at"], true)
		return
	}
	mode := k.str("timerAction")
	arg := "/s"
	if mode == "restart" {
		arg = "/r"
	}
	end := time.Now().Add(time.Duration(secs) * time.Second)
	bg(k, func() error {
		err := shutdownCmd(arg, "/t", strconv.Itoa(secs))
		if err == nil {
			post(func() { state.TimerEnd, state.TimerAction = end, mode; saveState() })
		}
		return err
	})
}

func runPowerPlan(mode, plan string) error {
	plans := powerPlans()
	if len(plans) == 0 {
		return errors.New("no power plans")
	}
	defer invalidate("plan")
	if mode == "fixed" {
		g, err := windows.GUIDFromString(plan)
		if err != nil {
			return errors.New("Select plan")
		}
		return setPlan(g)
	}
	act, _ := activePlan()
	next := plans[0]
	for i, p := range plans {
		if p.GUID == act {
			next = plans[(i+1)%len(plans)]
		}
	}
	return setPlan(next.GUID)
}

func ejectDrive(d string) error {
	out, err := powershell(30*time.Second, `$i=(New-Object -ComObject Shell.Application).Namespace(17).ParseName('`+d+`\');`+
		`if(-not $i){exit 2};$i.InvokeVerb('Eject');Start-Sleep -Milliseconds 1500;if(Test-Path '`+d+`\'){exit 3}`)
	if err != nil {
		if strings.Contains(err.Error(), "exit status 3") {
			return errors.New("Drive in use")
		}
		return fmt.Errorf("%v %s", err, strings.TrimSpace(out))
	}
	invalidate("drives")
	return nil
}

// ---------- cached system state ----------

func muteState(flow int) (bool, bool) {
	v, _, ok := cached(fmt.Sprintf("mute%d", flow), time.Second, func() (any, error) {
		var m bool
		var err error
		com.Do(func() { m, err = getMute(flow) })
		return m, err
	})
	if !ok {
		return false, false
	}
	return v.(bool), true
}

func volumeState() (float64, bool) {
	v, _, ok := cached("volume", time.Second, func() (any, error) {
		var f float64
		var err error
		com.Do(func() { f, err = getVolume() })
		return f, err
	})
	if !ok {
		return 0, false
	}
	return v.(float64), true
}

func radioState(kind int32) (on bool, err error, ok bool) {
	v, err, ok := cached(fmt.Sprintf("radio%d", kind), 2*time.Second, func() (any, error) {
		var on bool
		var err error
		comSlow.Do(func() { on, err = radioIsOn(kind) })
		return on, err
	})
	if !ok {
		return false, err, false
	}
	return v.(bool), err, true
}

type hotspotInfo struct {
	state   int32
	clients uint32
}

func hotspotStatus() (hotspotInfo, error, bool) {
	v, err, ok := cached("hotspot", 3*time.Second, func() (any, error) {
		var h hotspotInfo
		var err error
		com.Do(func() { h.state, h.clients, err = hotspotState() })
		return h, err
	})
	if !ok {
		return hotspotInfo{}, err, false
	}
	return v.(hotspotInfo), err, true
}

func vpnConnected(name string) bool { return vpnUp(name) }

type planInfo struct {
	active windows.GUID
	name   string
	plans  []powerPlan
}

func planStatus() (planInfo, bool) {
	v, _, ok := cached("plan", 3*time.Second, func() (any, error) {
		g, err := activePlan()
		if err != nil {
			return nil, err
		}
		return planInfo{active: g, name: planName(g), plans: powerPlans()}, nil
	})
	if !ok {
		return planInfo{}, false
	}
	return v.(planInfo), true
}

func recycleStatus() (int64, bool) {
	v, _, ok := cached("recycle", 5*time.Second, func() (any, error) {
		s, _, err := recycleBin()
		return s, err
	})
	if !ok {
		return 0, false
	}
	return v.(int64), true
}

// ---------- views ----------

func view(k *Key, now time.Time) render.View {
	v := render.View{}
	switch k.action {
	case "shutdown":
		v = render.View{Icon: "power", Label: k.label("Shutdown")}
	case "restart":
		v = render.View{Icon: "rotate-ccw", Label: k.label("Restart")}
	case "advancedrestart":
		v = render.View{Icon: "wrench", Label: k.label("Adv. Startup")}
	case "logoff":
		v = render.View{Icon: "log-out", Label: k.label("Sign Out")}
	case "lock":
		v = render.View{Icon: "lock", Label: k.label("Lock")}
	case "shutdowntimer":
		v = timerView(k, now)
	case "powerplan":
		v = render.View{Icon: "gauge", Label: k.label("Power Plan")}
		if pi, ok := planStatus(); ok {
			if k.str("planMode") == "fixed" {
				target := k.str("plan")
				v.Off = !strings.EqualFold(pi.active.String(), target)
				for _, p := range pi.plans {
					if strings.EqualFold(p.GUID.String(), target) {
						v.Label = k.label(p.Name)
					}
				}
			} else {
				v.Label = k.label(pi.name)
			}
		}
	case "keepawake":
		v = render.View{Icon: "coffee", Label: k.label("Keep Awake"), Off: !awake.on}
		if awake.on && !awake.until.IsZero() {
			v.Sub = tr("%s left", "noch %s", fdur(time.Until(awake.until).Seconds()+59))
		}
	case "speakermute":
		v = render.View{Icon: "volume-2", Label: k.label("Sound")}
		if m, ok := muteState(eRender); ok && m {
			v.Icon, v.Off, v.Label = "volume-x", true, k.label("Muted")
		}
	case "volume":
		icon, lbl := "volume-2", "Volume Up"
		switch k.str("volMode") {
		case "down":
			icon, lbl = "volume-1", "Volume Down"
		case "set":
			icon, lbl = "volume", tr("Set %d %%", "Auf %d %%", int(k.num("volTarget")))
		}
		v = render.View{Icon: icon, Label: k.label(lbl)}
		if k.flag("showValue") {
			if f, ok := volumeState(); ok {
				v.Value = fpct(f * 100)
			}
			if m, ok := muteState(eRender); ok && m {
				v.Value = "Muted"
			}
		}
	case "micmute":
		ptt := k.str("micMode") == "ptt"
		v = render.View{Icon: "mic", Label: k.label(map[bool]string{true: "Push-to-Talk", false: "Mic On"}[ptt])}
		if m, ok := muteState(eCapture); ok && m {
			v.Icon, v.Off = "mic-off", true
			if !ptt {
				v.Label = k.label("Mic Off")
			}
		}
	case "media":
		icons := map[string][2]string{"playpause": {"play", "Play/Pause"}, "next": {"skip-forward", "Next"}, "prev": {"skip-back", "Previous"}, "stop": {"square", "Stop"}}
		d, ok := icons[k.str("mediaFn")]
		if !ok {
			d = icons["playpause"]
		}
		v = render.View{Icon: d[0], Label: k.label(d[1])}
	case "bluetooth":
		v = radioView(k, radioBluetooth, "bluetooth", "Bluetooth")
	case "wifi":
		v = radioView(k, radioWiFi, "wifi", "Wi-Fi")
	case "hotspot":
		v = render.View{Icon: "radio-tower", Label: k.label("Hotspot"), Off: true}
		if h, err, ok := hotspotStatus(); ok && err == nil {
			switch h.state {
			case 1:
				v.Off = false
				if h.clients > 0 {
					v.Sub = tr("%d device(s)", "%d Gerät(e)", h.clients)
				}
			case 3:
				v.Sub = "…"
			}
		} else if err != nil {
			v.Sub = "unavailable"
		}
	case "flushdns":
		v = render.View{Icon: "brush-cleaning", Label: k.label("Flush DNS")}
	case "vpn":
		name := k.str("vpnName")
		v = render.View{Icon: "shield-off", Label: k.label(nz(name, "VPN")), Off: true}
		if name != "" && vpnConnected(name) {
			v.Icon, v.Off = "shield-check", false
		}
	case "recyclebin":
		v = render.View{Icon: "trash-2", Label: k.label("Recycle Bin")}
		if k.flag("showSize") {
			if s, ok := recycleStatus(); ok {
				if s == 0 {
					v.Sub = "empty"
				} else {
					v.Sub = fbytes(float64(s))
				}
			}
		}
	case "clipboard":
		v = render.View{Icon: "clipboard-x", Label: k.label("Clear Clipboard")}
	case "screenshot":
		switch k.str("shotMode") {
		case "full":
			v = render.View{Icon: "camera", Label: k.label("Full Screen")}
		case "window":
			v = render.View{Icon: "app-window", Label: k.label("Window")}
		default:
			v = render.View{Icon: "scan", Label: k.label("Region")}
		}
	case "taskmanager":
		v = render.View{Icon: "activity", Label: k.label("Task Manager")}
	case "restartexplorer":
		v = render.View{Icon: "folder-sync", Label: k.label("Restart Explorer")}
	case "killwindow":
		v = render.View{Icon: "square-x", Label: k.label("Kill Window")}
	case "settings":
		v = render.View{Icon: "settings", Label: k.label(pageLabel(k.str("page")))}
	case "ejectdrive":
		v = render.View{Icon: "usb", Label: k.label(tr("Eject %s", "%s auswerfen", strings.TrimSuffix(k.str("drive"), `\`)))}
	case "lockkeys":
		vk, _ := lockKeyVK(k.str("lockKey"))
		d := map[byte][2]string{vkCapital: {"arrow-big-up-dash", "Caps Lock"}, vkNumLock: {"hash", "Num Lock"}, vkScroll: {"scroll-text", "Scroll Lock"}}[vk]
		v = render.View{Icon: d[0], Label: k.label(d[1]), Off: !keyToggled(vk)}
	case "sysmon":
		v = sysmonView(k, now)
	default:
		v = render.View{Icon: "settings", Label: k.action}
	}

	// confirmation feedback
	if confirmable[k.action] {
		switch k.str("confirm") {
		case "hold":
			if k.pressed && !k.holdFired {
				v.Progress = math.Min(1, float64(now.Sub(k.pressedAt))/float64(holdTime))
				v.Label = "Hold…"
			}
		case "double":
			if now.Before(k.confirmUntil) {
				v.Label, v.Level = "Press again", 2
			}
		}
	}
	return v
}

func radioView(k *Key, kind int32, icon, name string) render.View {
	v := render.View{Icon: icon, Label: k.label(name)}
	on, err, ok := radioState(kind)
	switch {
	case ok && err == nil:
		if !on {
			v.Icon, v.Off = icon+"-off", true
		}
	case err != nil:
		v.Icon, v.Off, v.Sub = icon+"-off", true, "not found"
	}
	return v
}

func timerView(k *Key, now time.Time) render.View {
	if state.TimerEnd.IsZero() {
		min := k.num("minutes")
		val := fmt.Sprintf("%s min", fnum(min, 0))
		if min >= 60 && math.Mod(min, 60) == 0 {
			val = fmt.Sprintf("%d h", int(min/60))
		}
		if k.str("timerMode") == "at" {
			val = tr("at %s", "um %s", strings.TrimSpace(k.str("timeAt")))
		}
		lbl := "Shutdown Timer"
		if k.str("timerAction") == "restart" {
			lbl = "Restart Timer"
		}
		return render.View{Icon: "timer", Value: val, Label: k.label(lbl)}
	}
	left := time.Until(state.TimerEnd)
	if left < 0 {
		left = 0
	}
	s := int(left.Seconds() + 0.999)
	val := fmt.Sprintf("%d:%02d", s/60, s%60)
	if s >= 3600 {
		val = fmt.Sprintf("%d:%02d:%02d", s/3600, (s%3600)/60, s%60)
	}
	v := render.View{Icon: "timer-off", Value: val, Label: "Cancel"}
	if warn := k.num("warnMin"); warn > 0 && left <= time.Duration(warn*float64(time.Minute)) {
		if (now.UnixMilli()/500)%2 == 0 {
			v.Level = 2
		}
	}
	return v
}

func nz(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ---------- settings pages ----------

var settingsPages = [][3]string{
	{"", "Settings (Home)", "Einstellungen (Start)"},
	{"bluetooth", "Bluetooth & devices", "Bluetooth & Geräte"},
	{"network-wifi", "Wi-Fi", "WLAN"},
	{"network-status", "Network status", "Netzwerkstatus"},
	{"network-vpn", "VPN", "VPN"},
	{"network-mobilehotspot", "Mobile hotspot", "Mobiler Hotspot"},
	{"sound", "Sound", "Sound"},
	{"apps-volume", "Volume mixer", "Lautstärkemixer"},
	{"display", "Display", "Bildschirm"},
	{"nightlight", "Night light", "Nachtmodus"},
	{"personalization", "Personalization", "Personalisierung"},
	{"colors", "Colors / Dark mode", "Farben / Dark Mode"},
	{"taskbar", "Taskbar", "Taskleiste"},
	{"notifications", "Notifications", "Benachrichtigungen"},
	{"quiethours", "Do not disturb / Focus", "Nicht stören / Fokus"},
	{"powersleep", "Power & battery", "Energie & Akku"},
	{"batterysaver", "Energy saver", "Energiesparmodus"},
	{"storagesense", "Storage", "Speicher"},
	{"appsfeatures", "Installed apps", "Installierte Apps"},
	{"defaultapps", "Default apps", "Standard-Apps"},
	{"startupapps", "Startup apps", "Autostart-Apps"},
	{"privacy-microphone", "Privacy: Microphone", "Datenschutz: Mikrofon"},
	{"privacy-webcam", "Privacy: Camera", "Datenschutz: Kamera"},
	{"privacy-location", "Privacy: Location", "Datenschutz: Standort"},
	{"windowsupdate", "Windows Update", "Windows Update"},
	{"windowsdefender", "Windows Security", "Windows-Sicherheit"},
	{"printers", "Printers & scanners", "Drucker & Scanner"},
	{"mousetouchpad", "Mouse / Touchpad", "Maus / Touchpad"},
	{"typing", "Typing / Keyboard", "Eingabe / Tastatur"},
	{"dateandtime", "Date & time", "Datum & Uhrzeit"},
	{"regionlanguage", "Language & region", "Sprache & Region"},
	{"gaming-gamemode", "Game Mode", "Spielmodus"},
	{"about", "About / System info", "Info / Systeminfo"},
	{"recovery", "Recovery", "Wiederherstellung"},
	{"easeofaccess", "Accessibility", "Barrierefreiheit"},
}

func pageLabel(p string) string {
	for _, e := range settingsPages {
		if e[0] == p {
			l := e[1]
			if isDE() {
				l = e[2]
			}
			if i := strings.Index(l, " ("); i > 0 {
				l = l[:i]
			}
			return l
		}
	}
	return T("Settings")
}

// ---------- property inspector data sources ----------

type piItem struct {
	Label    string   `json:"label"`
	Value    string   `json:"value"`
	Children []piItem `json:"children,omitempty"`
}

func dataSource(action, ctx, event string) {
	reply := func(items []piItem) {
		if items == nil {
			items = []piItem{}
		}
		sd.toPI(action, ctx, map[string]any{"event": event, "items": items})
	}
	switch event {
	case "getFonts":
		go func() {
			fams := render.Families()
			items := make([]piItem, 0, len(fams))
			for _, f := range fams {
				items = append(items, piItem{Label: f, Value: f})
			}
			if len(items) == 0 {
				items = append(items, piItem{Label: "Segoe UI", Value: "Segoe UI"})
			}
			reply(items)
		}()
	case "getPowerPlans":
		go func() {
			var items []piItem
			for _, p := range powerPlans() {
				items = append(items, piItem{Label: p.Name, Value: p.GUID.String()})
			}
			reply(items)
		}()
	case "getVpns":
		go func() {
			var items []piItem
			for _, n := range vpnProfiles() {
				items = append(items, piItem{Label: n, Value: n})
			}
			if len(items) == 0 {
				items = append(items, piItem{Label: T("(no VPN profiles found)"), Value: ""})
			}
			reply(items)
		}()
	case "getDrives":
		go func() {
			var items []piItem
			for _, d := range drives() {
				l := d.Letter
				if d.Label != "" {
					l += " " + d.Label
				}
				if d.Type == windows.DRIVE_REMOVABLE {
					l += T(" (removable)")
				}
				items = append(items, piItem{Label: l, Value: d.Letter})
			}
			sort.Slice(items, func(i, j int) bool { return items[i].Value < items[j].Value })
			reply(items)
		}()
	case "getAdapters":
		go func() {
			items := []piItem{{Label: T("All adapters"), Value: ""}}
			if arr, ok := pdh.Array(`\Network Interface(*)\Bytes Received/sec`, true); ok {
				seen := map[string]bool{}
				for _, it := range arr {
					if !seen[it.Name] {
						seen[it.Name] = true
						items = append(items, piItem{Label: it.Name, Value: it.Name})
					}
				}
			}
			reply(items)
		}()
	case "getPages":
		items := make([]piItem, 0, len(settingsPages))
		for _, p := range settingsPages {
			l := p[1]
			if isDE() {
				l = p[2]
			}
			items = append(items, piItem{Label: l, Value: p[0]})
		}
		reply(items)
	}
}
