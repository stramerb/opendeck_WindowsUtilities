// Generates manifest.json and all static icons of the .sdPlugin folder.
// Usage: go run ./tools/genicons <path/to/com.stramerb.winutils.sdPlugin>
package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

type action struct {
	id, name, tooltip, icon, label, bg string
	multi                              bool
	deName, deTooltip                  string
}

var actions = []action{
	{"shutdown", "Shut Down", "Shuts down the PC (confirmation configurable).", "power", "Shutdown", "#991b1b", true, "Herunterfahren", "Fährt den PC herunter (Bestätigung einstellbar)."},
	{"restart", "Restart", "Restarts the PC (confirmation configurable).", "rotate-ccw", "Restart", "#c2410c", true, "Neustart", "Startet den PC neu (Bestätigung einstellbar)."},
	{"advancedrestart", "Restart: Advanced Startup", "Restarts into the Windows recovery menu.", "wrench", "Adv. Startup", "#92400e", true, "Neustart: erweiterte Optionen", "Neustart ins Windows-Wiederherstellungsmenü."},
	{"logoff", "Sign Out", "Signs out the current user.", "log-out", "Sign Out", "#4338ca", true, "Abmelden", "Meldet den aktuellen Benutzer ab."},
	{"lock", "Lock Screen", "Locks the PC (like Win+L).", "lock", "Lock", "#1e40af", true, "Bildschirm sperren", "Sperrt den PC (wie Win+L)."},
	{"shutdowntimer", "Shutdown Timer", "Shut down / restart after X minutes. Press again to cancel.", "timer", "Timer", "#7c2d12", false, "Shutdown-Timer", "Herunterfahren/Neustart nach X Minuten. Nochmal drücken = abbrechen."},
	{"powerplan", "Power Plan", "Switches the power plan (fixed or cycling).", "gauge", "Power Plan", "#4d7c0f", true, "Energiesparplan", "Wechselt den Energiesparplan (fest oder der Reihe nach)."},
	{"keepawake", "Keep Awake", "Prevents sleep (and optionally display off). Toggle.", "coffee", "Keep Awake", "#b45309", false, "Wach halten", "Verhindert Standby (und optional Bildschirm-Aus). Toggle."},
	{"speakermute", "Mute Sound", "Speakers mute / unmute. Toggle.", "volume-2", "Sound", "#1f2937", true, "Ton stumm", "Lautsprecher stumm / an. Toggle."},
	{"volume", "Volume", "Volume up, down or to a fixed value. Hold to repeat.", "volume-2", "Volume Up", "#1f2937", true, "Lautstärke", "Lauter, leiser oder auf festen Wert. Gedrückt halten wiederholt."},
	{"micmute", "Mute Microphone", "Microphone mute / unmute or push-to-talk.", "mic", "Mic On", "#1f2937", false, "Mikrofon stumm", "Mikrofon stumm / an oder Push-to-Talk."},
	{"media", "Media", "Play/pause, next, previous, stop.", "play", "Play/Pause", "#1f2937", true, "Medien", "Play/Pause, Weiter, Zurück, Stop."},
	{"bluetooth", "Bluetooth", "Bluetooth on / off. Toggle.", "bluetooth", "Bluetooth", "#1d4ed8", true, "Bluetooth", "Bluetooth an / aus. Toggle."},
	{"wifi", "Wi-Fi", "Wi-Fi on / off. Toggle.", "wifi", "Wi-Fi", "#0369a1", true, "WLAN", "WLAN an / aus. Toggle."},
	{"hotspot", "Mobile Hotspot", "Mobile hotspot on / off. Toggle.", "radio-tower", "Hotspot", "#0f766e", true, "Mobiler Hotspot", "Mobilen Hotspot an / aus. Toggle."},
	{"flushdns", "Flush DNS Cache", "ipconfig /flushdns", "brush-cleaning", "Flush DNS", "#1f2937", true, "DNS-Cache leeren", "ipconfig /flushdns"},
	{"vpn", "VPN", "Connect / disconnect a Windows VPN profile. Toggle.", "shield-check", "VPN", "#15803d", true, "VPN", "Windows-VPN-Profil verbinden / trennen. Toggle."},
	{"recyclebin", "Empty Recycle Bin", "Empties the recycle bin, shows its size.", "trash-2", "Recycle Bin", "#1f2937", true, "Papierkorb leeren", "Leert den Papierkorb, zeigt die Größe."},
	{"clipboard", "Clear Clipboard", "Clears the clipboard and its history.", "clipboard-x", "Clear Clipboard", "#1f2937", true, "Zwischenablage leeren", "Leert Zwischenablage und Verlauf."},
	{"screenshot", "Screenshot", "Region (Snipping Tool), full screen or active window.", "scan", "Region", "#1f2937", true, "Screenshot", "Bereich (Snipping Tool), Vollbild oder aktives Fenster."},
	{"taskmanager", "Task Manager", "Opens the Task Manager.", "activity", "Task Manager", "#1f2937", true, "Task-Manager", "Öffnet den Task-Manager."},
	{"restartexplorer", "Restart Explorer", "Restarts explorer.exe (frozen taskbar).", "folder-sync", "Restart Explorer", "#1f2937", true, "Explorer neu starten", "Startet explorer.exe neu (hängende Taskleiste)."},
	{"killwindow", "Kill Window", "Terminates the foreground app (hold).", "square-x", "Kill Window", "#9f1239", true, "Fenster beenden", "Beendet die App im Vordergrund (halten)."},
	{"settings", "Windows Settings", "Opens a page of the Windows settings.", "settings", "Settings", "#1f2937", true, "Windows-Einstellung", "Öffnet eine Seite der Windows-Einstellungen."},
	{"ejectdrive", "Eject USB", "Safely ejects a drive.", "usb", "Eject", "#1f2937", true, "USB auswerfen", "Wirft ein Laufwerk sicher aus."},
	{"lockkeys", "Caps / Num / Scroll Lock", "Toggles the key and shows its state.", "arrow-big-up-dash", "Caps Lock", "#15803d", true, "Caps / Num / Scroll Lock", "Schaltet die Taste um und zeigt den Zustand."},
	{"sysmon", "System Monitor", "CPU, RAM, GPU, drives, network, battery, clock … (choose in settings).", "cpu", "CPU", "#1f2937", false, "Systemanzeige", "CPU, RAM, GPU, Laufwerke, Netzwerk, Akku, Uhr … (Auswahl in den Einstellungen)."},
}

func write(path string, data []byte) {
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		panic(err)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func main() {
	out := os.Args[1]
	render.ScanFonts([]string{"/usr/share/fonts/truetype/dejavu"})
	st := render.Style{BgMode: "solid", Icon: "#ffffff", Text: "#ffffff", Font: "DejaVu Sans", IconScale: 1, TextScale: 1, Overall: 1, Stroke: 2, ShowIcon: true, ShowLabel: true}

	var mActions []map[string]any
	deLoc := map[string]any{
		"Name":        "Windows Utilities",
		"Description": "Windows-Standardfunktionen (Power, Audio, Bluetooth/WLAN, Hotspot, VPN, Tools) und Systemanzeigen. Ohne Admin-Rechte.",
	}
	for _, a := range actions {
		if !render.HasIcon(a.icon) {
			panic("icon missing: " + a.icon)
		}
		write(filepath.Join(out, "icons/actions", a.id+".png"), must(render.RenderIcon(a.icon, "#d8d8d8", 20, 2.2)))
		write(filepath.Join(out, "icons/actions", a.id+"@2x.png"), must(render.RenderIcon(a.icon, "#d8d8d8", 40, 2)))
		s := st
		s.Bg = a.bg
		v := render.View{Icon: a.icon, Label: a.label}
		if a.id == "sysmon" {
			v = render.View{Icon: "cpu", Label: "CPU", LabelTop: true, Value: "23 %"}
		}
		big := must(render.Render(v, s))
		write(filepath.Join(out, "icons/keys", a.id+"@2x.png"), big)
		write(filepath.Join(out, "icons/keys", a.id+".png"), must(render.Scale(big, 72)))
		deLoc["com.stramerb.winutils."+a.id] = map[string]any{"Name": a.deName, "Tooltip": a.deTooltip}
		mActions = append(mActions, map[string]any{
			"UUID":                    "com.stramerb.winutils." + a.id,
			"Name":                    a.name,
			"Tooltip":                 a.tooltip,
			"Icon":                    "icons/actions/" + a.id,
			"Controllers":             []string{"Keypad"},
			"PropertyInspectorPath":   "ui/inspector.html",
			"SupportedInMultiActions": a.multi,
			"UserTitleEnabled":        false,
			"States":                  []map[string]any{{"Image": "icons/keys/" + a.id, "ShowTitle": false}},
		})
	}

	// plugin + category icons
	pst := st
	pst.BgMode, pst.Bg, pst.Bg2, pst.ShowLabel, pst.IconScale = "gradient", "#2563eb", "#1e1b4b", false, 1.15
	pl := must(render.Render(render.View{Icon: "monitor-cog"}, pst))
	write(filepath.Join(out, "icons/plugin@2x.png"), pl)
	write(filepath.Join(out, "icons/plugin.png"), must(render.Scale(pl, 72)))
	write(filepath.Join(out, "icons/category.png"), must(render.RenderIcon("monitor-cog", "#d8d8d8", 28, 2)))
	write(filepath.Join(out, "icons/category@2x.png"), must(render.RenderIcon("monitor-cog", "#d8d8d8", 56, 2)))

	manifest := map[string]any{
		"$schema":      "https://schemas.elgato.com/streamdeck/plugins/manifest.json",
		"SDKVersion":   2,
		"Name":         "Windows Utilities",
		"Version":      "1.0.0.0",
		"Author":       "Benjamin Stramer",
		"Description":  "Standard Windows functions (power, audio, Bluetooth/Wi-Fi, hotspot, VPN, tools) and system monitors on OpenDeck keys. No admin rights needed.",
		"URL":          "https://github.com/stramerb",
		"Icon":         "icons/plugin",
		"Category":     "Windows Utilities",
		"CategoryIcon": "icons/category",
		"CodePath":     "winutils.exe",
		"CodePathWin":  "winutils.exe",
		"Software":     map[string]any{"MinimumVersion": "6.4"},
		"OS":           []map[string]any{{"Platform": "windows", "MinimumVersion": "10"}},
		"Actions":      mActions,
	}
	b, _ := json.MarshalIndent(manifest, "", "  ")
	write(filepath.Join(out, "manifest.json"), append(b, '\n'))
	// OpenDeck reads <lang>.json with action UUIDs at top level
	b, _ = json.MarshalIndent(deLoc, "", "  ")
	write(filepath.Join(out, "de.json"), append(b, '\n'))
}
