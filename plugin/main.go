//go:build windows

// Windows Utilities – an OpenDeck / Stream Deck plugin (native Windows backend).
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	_ "time/tzdata"

	"github.com/stramerb/opendeck_winutils/internal/render"
)

const uuidPrefix = "com.stramerb.winutils."

// Key is one placed action instance.
type Key struct {
	ctx, uuid, action string
	settings          map[string]any

	pressed      bool
	pressedAt    time.Time
	holdFired    bool
	confirmUntil time.Time
	repeatAt     time.Time

	flash      string
	flashWarn  bool
	flashUntil time.Time

	lpPending bool // waiting to see whether this is a long press

	hist          map[string][]float64
	lastSample    time.Time
	sampled       render.View
	sampledMetric string
	micUntil      time.Time
	lastKey       string
}

var (
	pluginUUID string
	sd         *sdConn
	keys       = map[string]*Key{}
	mainCh     = make(chan func(), 64)
	redrawCh   = make(chan struct{}, 1)
	com        *comExec // fast COM calls (audio, state reads)
	comSlow    *comExec // slow COM calls (toggling radios, hotspot)
)

func main() {
	port := flag.String("port", "", "")
	uuid := flag.String("pluginUUID", "", "")
	reg := flag.String("registerEvent", "", "")
	info := flag.String("info", "", "")
	flag.Parse()
	setLanguageFromInfo(*info)

	logPath := filepath.Join(os.TempDir(), "opendeck-winutils.log")
	if st, err := os.Stat(logPath); err == nil && st.Size() > 1<<20 {
		os.Remove(logPath)
	}
	if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
		log.SetOutput(f)
	}
	log.Printf("start, port %s, language %s", *port, lang)
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(32 << 20) // soft limit: keeps the Go heap small

	go render.ScanFonts([]string{
		filepath.Join(os.Getenv("WINDIR"), "Fonts"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts"),
	})
	com = newComExec("com")
	comSlow = newComExec("comSlow")
	startAwakeThread()
	loadState()
	go pdh.loop()

	var err error
	pluginUUID = *uuid
	sd, err = dial(*port, *uuid, *reg)
	if err != nil {
		log.Fatalf("connect: %v", err)
	}
	events := make(chan inMsg, 64)
	go sd.read(events)

	tick := time.NewTicker(100 * time.Millisecond)
	for {
		select {
		case m, ok := <-events:
			if !ok {
				shutdownCleanup()
				return
			}
			handle(m)
		case f := <-mainCh:
			f()
		case <-redrawCh:
			refresh()
		case <-tick.C:
			refresh()
		}
	}
}

var lock struct {
	at     time.Time
	locked bool
}

// isLocked checks the session state at most every 2 s.
func isLocked(now time.Time) bool {
	if now.Sub(lock.at) >= 2*time.Second {
		was := lock.locked
		lock.at, lock.locked = now, sessionLocked()
		if lock.locked && !was {
			log.Printf("session locked: pausing")
			for _, k := range keys {
				k.micUntil = time.Time{}
			}
			com.Do(micClose)
		} else if was && !lock.locked {
			log.Printf("session unlocked: resuming")
			invalidateAll()
		}
	}
	return lock.locked
}

// post runs f on the main loop (used by background goroutines).
func post(f func()) { mainCh <- f }

func requestRedraw() {
	select {
	case redrawCh <- struct{}{}:
	default:
	}
}

func handle(m inMsg) {
	var p struct {
		Settings map[string]any `json:"settings"`
		Event    string         `json:"event"`
		Manual   bool           `json:"manual"`
	}
	json.Unmarshal(m.Payload, &p)
	k := keys[m.Context]
	if k == nil && strings.HasPrefix(m.Action, uuidPrefix) && (m.Event == "didReceiveSettings" || (m.Event == "sendToPlugin" && p.Event == "saveSettings")) {
		log.Printf("settings for unknown key %s – adopting it", m.Context)
		k = &Key{ctx: m.Context, uuid: m.Action, action: strings.TrimPrefix(m.Action, uuidPrefix), settings: map[string]any{}}
		keys[m.Context] = k
	}
	switch m.Event {
	case "willAppear", "didReceiveSettings", "sendToPlugin":
		if p.Event == "" || p.Event == "saveSettings" {
			log.Printf("%s %s [%s] settings=%v", m.Event, strings.TrimPrefix(m.Action, uuidPrefix), m.Context, p.Settings)
		}
	}

	switch m.Event {
	case "willAppear":
		if k == nil {
			k = &Key{ctx: m.Context, uuid: m.Action, action: strings.TrimPrefix(m.Action, uuidPrefix)}
			keys[m.Context] = k
		}
		k.settings = orEmpty(p.Settings)
		k.lastKey = ""
		sd.setTitle(k.ctx, "")
		onAppear(k)
	case "willDisappear":
		if k != nil {
			delete(keys, m.Context)
			onDisappear(k)
		}
	case "didReceiveSettings":
		if k != nil {
			old := k.settings
			k.settings = orEmpty(p.Settings)
			onSettings(k, old)
			k.lastKey = ""
		}
	case "keyDown":
		if k != nil {
			keyDown(k)
		}
	case "keyUp":
		if k != nil {
			keyUpEv(k)
		}
	case "propertyInspectorDidAppear":
		sd.toPI(m.Action, m.Context, map[string]any{"event": "defaults", "values": defaultsFor(strings.TrimPrefix(m.Action, uuidPrefix))})
	case "sendToPlugin":
		if p.Event == "getDefaults" { // the inspector asks for the real defaults itself
			sd.toPI(m.Action, m.Context, map[string]any{"event": "defaults", "values": defaultsFor(strings.TrimPrefix(m.Action, uuidPrefix))})
			break
		}
		if p.Event == "saveSettings" { // explicit save from the property inspector
			if k != nil && p.Settings != nil {
				old := k.settings
				k.settings = p.Settings
				onSettings(k, old)
				k.lastKey = ""
				sd.setSettings(k.ctx, k.settings) // persist in OpenDeck
				if p.Manual {
					flash(k, "Saved", false)
				}
			}
			break
		}
		dataSource(m.Action, m.Context, p.Event)
	case "systemDidWakeUp":
		invalidateAll()
	}
	refresh()
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// refresh recomputes every key's view and sends images that changed.
func refresh() {
	now := time.Now()
	tickGlobal(now)
	if isLocked(now) {
		return // nothing is visible: no sampling, no images
	}
	for _, k := range keys {
		tickKey(k, now)
		v := view(k, now)
		if k.flash != "" && now.Before(k.flashUntil) {
			v.Label = k.flash
			if k.flashWarn {
				v.Level = 2
			}
			v.Progress = 0
			v.Rows = nil
		}
		translateView(&v)
		st := k.style()
		key := v.Key(st)
		if key == k.lastKey {
			continue
		}
		png, err := render.Render(v, st)
		if err != nil {
			log.Printf("render %s: %v", k.action, err)
			continue
		}
		k.lastKey = key
		sd.setImage(k.ctx, png)
	}
}

func flash(k *Key, text string, warn bool) {
	k.flash, k.flashWarn, k.flashUntil = text, warn, time.Now().Add(1800*time.Millisecond)
}

// toggles show their new state on the key, so no extra checkmark
var quietOK = map[string]bool{"speakermute": true, "micmute": true, "bluetooth": true, "wifi": true, "hotspot": true, "vpn": true, "powerplan": true}

// done reports the result of a background action on its key.
func done(k *Key, err error) {
	post(func() {
		if err != nil {
			log.Printf("%s: %v", k.action, err)
			sd.showAlert(k.ctx)
			msg := T(err.Error())
			if len([]rune(msg)) > 28 {
				msg = string([]rune(msg)[:27]) + "…"
			}
			flash(k, msg, true)
		} else if !quietOK[k.action] {
			sd.showOk(k.ctx)
		}
	})
	requestRedraw()
}

// ---------- background value cache ----------

type cacheEntry struct {
	mu   sync.Mutex
	val  any
	err  error
	ok   bool
	at   time.Time
	busy bool
}

var cache sync.Map

// cached returns the last value of fn and refreshes it in the background when older than ttl.
func cached(key string, ttl time.Duration, fn func() (any, error)) (any, error, bool) {
	e, _ := cache.LoadOrStore(key, &cacheEntry{})
	c := e.(*cacheEntry)
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.at) >= ttl && !c.busy {
		c.busy = true
		go func() {
			v, err := fn()
			c.mu.Lock()
			c.busy, c.at = false, time.Now()
			if err == nil {
				c.val, c.ok = v, true
			}
			c.err = err
			c.mu.Unlock()
			requestRedraw()
		}()
	}
	return c.val, c.err, c.ok
}

func invalidate(key string) {
	if e, ok := cache.Load(key); ok {
		c := e.(*cacheEntry)
		c.mu.Lock()
		c.at = time.Time{}
		c.mu.Unlock()
	}
}

func invalidateAll() {
	cache.Range(func(k, _ any) bool { invalidate(k.(string)); return true })
}

// ---------- persisted state (shutdown timer survives plugin restarts) ----------

type persisted struct {
	TimerEnd    time.Time `json:"timerEnd"`
	TimerAction string    `json:"timerAction"`
}

var state persisted

func statePath() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "opendeck-winutils", "state.json")
}

func loadState() {
	if b, err := os.ReadFile(statePath()); err == nil {
		json.Unmarshal(b, &state)
	}
	if time.Now().After(state.TimerEnd) {
		state.TimerEnd = time.Time{}
	}
}

func saveState() {
	p := statePath()
	os.MkdirAll(filepath.Dir(p), 0o755)
	b, _ := json.Marshal(state)
	os.WriteFile(p, b, 0o644)
}
