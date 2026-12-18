//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

// UI language: English by default, German when OpenDeck runs in German.
var lang = "en"

func setLanguageFromInfo(info string) {
	var i struct {
		Application struct {
			Language string `json:"language"`
		} `json:"application"`
	}
	if json.Unmarshal([]byte(info), &i) == nil && strings.HasPrefix(strings.ToLower(i.Application.Language), "de") {
		lang = "de"
	}
}

func isDE() bool { return lang == "de" }

// T translates a fixed English text.
func T(s string) string {
	if !isDE() {
		return s
	}
	if d, ok := de[s]; ok {
		return d
	}
	return s
}

// tr formats with the English or German pattern.
func tr(en, deFmt string, args ...any) string {
	if isDE() {
		return fmt.Sprintf(deFmt, args...)
	}
	return fmt.Sprintf(en, args...)
}

func translateView(v *render.View) {
	if !isDE() {
		return
	}
	v.Label, v.Value, v.Sub = T(v.Label), T(v.Value), T(v.Sub)
	for i := range v.Lines {
		v.Lines[i] = T(v.Lines[i])
	}
}

var wdEN = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
var wdDE = []string{"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"}
var wdLongEN = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
var wdLongDE = []string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

func weekday(t time.Time) string {
	if isDE() {
		return wdDE[t.Weekday()]
	}
	return wdEN[t.Weekday()]
}

func weekdayLong(t time.Time) string {
	if isDE() {
		return wdLongDE[t.Weekday()]
	}
	return wdLongEN[t.Weekday()]
}

func dateShort(t time.Time) string {
	if isDE() {
		return t.Format("02.01.")
	}
	return t.Format("Jan 2")
}

var de = map[string]string{
	"Shutdown": "Herunterfahren", "Restart": "Neustart", "Adv. Startup": "Erweit. Start", "Sign Out": "Abmelden",
	"Lock": "Sperren", "Power Plan": "Energieplan", "Keep Awake": "Wach halten", "Sound": "Ton", "Muted": "Stumm",
	"Volume Up": "Lauter", "Volume Down": "Leiser", "Mic On": "Mikro an", "Mic Off": "Mikro aus", "Next": "Weiter",
	"Previous": "Zurück", "Wi-Fi": "WLAN", "unavailable": "nicht verfügbar", "Flush DNS": "DNS leeren",
	"Recycle Bin": "Papierkorb", "empty": "leer", "Clear Clipboard": "Ablage leeren", "Full Screen": "Vollbild",
	"Window": "Fenster", "Region": "Bereich", "Task Manager": "Task-Manager", "Restart Explorer": "Explorer neu",
	"Kill Window": "Fenster beenden", "Settings": "Einstellungen", "not found": "nicht gefunden",
	"Shutdown Timer": "Shutdown-Timer", "Restart Timer": "Neustart-Timer", "Cancel": "Abbrechen", "Hold…": "Halten…",
	"Press again": "Nochmal drücken", "Hold!": "Halten!", "Select VPN": "VPN wählen", "Disconnecting…": "Trenne…",
	"Connecting…": "Verbinde…", "Check minutes": "Minuten prüfen", "Select drive": "Laufwerk wählen",
	"Drive in use": "Laufwerk belegt", "no power plans": "keine Energiepläne", "Select plan": "Plan wählen",
	"(no VPN profiles found)": "(keine VPN-Profile gefunden)", " (removable)": " (Wechseldatenträger)",
	"CPU Core Max": "CPU-Kern max", "CPU Clock": "CPU-Takt", "RAM Used": "RAM belegt", "RAM Free": "RAM frei",
	"Processes": "Prozesse", "Activity": "Aktivität", "Network": "Netzwerk", "since start": "seit Start",
	"Local IP": "Lokale IP", "Public IP": "Öffentliche IP", "Wi-Fi Signal": "WLAN-Signal", "Battery": "Akku",
	"Time Left": "Restlaufzeit", "Volume": "Lautstärke", "Output": "Ausgabe", "Mic Level": "Mikro-Pegel",
	"Idle": "Leerlauf", "PC Name": "PC-Name", "User": "Benutzer", "Limited": "Eingeschränkt", "Local only": "Nur lokal",
	"Connected": "Verbunden", "Disconnected": "Getrennt", "no battery": "kein Akku", "Charging": "Lädt",
	"On AC": "Netzbetrieb", "AC": "Netz", "charging": "lädt", "calculating": "wird berechnet", "required": "nötig",
	"not required": "nicht nötig", "Calendar Week": "Kalenderwoche", "Traffic since start": "Traffic seit Start",
	"↓ since start": "↓ seit Start", "↑ since start": "↑ seit Start", " free": " frei", " Activity": " Aktivität",
	" Read": " Lesen", " Write": " Schreiben", " Read+Write": " Lesen+Schreiben", "Read ": "Lesen ", "Write ": "Schreib. ",
	"Wk ": "KW ", "Uptime": "Uptime", "Commit": "Commit", "Ping": "Ping", "Internet": "Internet",
	"Reboot": "Neustart", "Top": "Top", "Download": "Download", "Upload": "Upload",
	"no device": "kein Gerät", "no name": "kein Name", "canceled": "abgebrochen", "timeout": "Zeitüberschreitung",
	"not present": "nicht vorhanden", "no Wi-Fi": "kein WLAN", "no signal": "kein Signal",
	"no internet connection": "keine Internetverbindung", "unknown host": "Host unbekannt",
	"ICMP unavailable": "ICMP nicht verfügbar", "no reply": "keine Antwort", "error": "Fehler",
	"no WLAN service": "kein WLAN-Dienst", "access denied": "kein Zugriff", "not connected": "nicht verbunden",
	"clipboard busy": "Zwischenablage belegt", "no window": "kein Fenster", "protected": "geschützt",
	"Saved":          "Gespeichert",
	"Template saved": "Vorlage gespeichert", "Check time": "Uhrzeit prüfen", "All adapters": "Alle Adapter",
	" used": " belegt", "loss": "Verlust", "10 s test": "10 s Test", "Press": "Drücken", "VPN on": "VPN an",
	"IP leak?": "IP-Leck?", "Other IP": "Fremde IP", "Own IP": "Eigene IP", "Plugin Load": "Plugin-Last",
	"Mic Check": "Mic-Check", "Wk": "KW", "unknown route": "Route unbekannt", "Read": "Lesen", "Write": "Schreiben",
}
