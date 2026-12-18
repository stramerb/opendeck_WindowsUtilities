# OpenDeck Windows Utilities

Standard Windows functions and live system monitors for [OpenDeck](https://github.com/nekename/OpenDeck) – power, audio, Bluetooth / Wi-Fi, hotspot, VPN, handy tools and 40+ sensors on your Stream Deck keys. Also works with the Elgato Stream Deck software.

- **No admin rights needed** – everything runs as a normal user, no UAC prompts.
- **Native and light** – one small Go executable, well under 1 % CPU and about 15–30 MB RAM.
- **English by default**, German when OpenDeck is set to German (keys, settings panel and action list).

![Preview](docs/preview.png)

## Install

1. Download `com.stramerb.winutils.sdPlugin.zip` from the [latest release](../../releases/latest).
2. Close OpenDeck.
3. Unzip it to `%appdata%\opendeck\plugins` (you get the folder `com.stramerb.winutils.sdPlugin`).
4. Start OpenDeck → the category **Windows Utilities** appears.

Updating works the same way: close OpenDeck, replace the folder, start it again. Your key settings are kept.

> Windows Defender / SmartScreen may warn about the unsigned `winutils.exe` the first time. It is built from this repository by GitHub Actions (see [Build](#build)).

## Actions

| Group | Action | What it does |
|---|---|---|
| **Power** | Shut down, Restart, Restart (advanced startup), Sign out | Confirmation per key: none / hold 0.8 s / press twice |
| | Lock screen | Like Win+L |
| | Shutdown timer | In X minutes or at a time of day (e.g. 23:30), shut down or restart. Countdown on the key, press again to cancel, blinks shortly before |
| | Power plan | Activate a fixed plan or cycle through all |
| | Keep awake | Toggle that prevents sleep (optionally keeps the display on), with auto-off |
| **Audio** | Mute sound | Toggle; stays in sync when muted elsewhere |
| | Volume | Up / down / set to a value; hold to repeat; shows the current volume |
| | Mute microphone | Toggle or push-to-talk |
| | Media | Play/pause, next, previous, stop |
| **Network** | Bluetooth, Wi-Fi, Mobile hotspot | Toggles that show the real state |
| | VPN | Connect / disconnect a Windows VPN profile |
| | Flush DNS cache | `ipconfig /flushdns` |
| **Tools** | Empty recycle bin | Shows its size on the key |
| | Clear clipboard | Including the clipboard history |
| | Screenshot | Region (Snipping Tool), full screen or active window |
| | Task Manager, Restart Explorer, Kill window | Kill window terminates the app in the foreground (hold to confirm) |
| | Windows settings | Opens one of 35 settings pages |
| | Eject USB | Safely ejects a drive |
| | Caps / Num / Scroll Lock | Toggles the key and shows its state |
| **Monitor** | System monitor | One key, 40+ sensors – see below |

**Toggles turn things off and on again** – the key always shows the current state, including changes made outside OpenDeck.

**Long press** (≥ 0.6 s) opens the matching Windows settings page: Sound, Mic, Bluetooth, Wi-Fi, Hotspot, VPN, Keep awake, Power plan, Flush DNS, Clipboard, Lock keys. Recycle bin opens the bin, Screenshot opens the screenshots folder, system monitors open Task Manager, network, sound, date & time … Can be switched off per key.

## System monitor

| Group | Sensors |
|---|---|
| CPU / RAM / GPU | CPU usage, busiest core, CPU clock, RAM (% or GB, used / total), RAM used / free, commit, GPU usage, VRAM, **top processes**, process count |
| Drives | Free / used space (GB or %), activity, **read / write per partition**, recycle bin size |
| Network | **Download / upload** (all adapters or one), traffic since start, **ping with jitter and packet loss**, online status, local IP, public IP, Wi-Fi signal, **VPN status** |
| Battery | Charge level, charging / battery, time left |
| Audio | Volume, output device, **mic check** |
| System / time | Uptime, **clock / date / calendar week with custom formats** and time zone, idle time, restart pending, active power plan, PC name, user, **load** of this plugin or of OpenDeck in total |

Options per sensor:

- **Parts on/off:** icon, caption, value and detail line (e.g. "9.9 / 16 GB", the date under the clock, the process name).
- **Top processes:** by CPU or RAM, one rank (#1–#4) or a top-2–4 table, name / value on or off, name length, decimals.
- **Rates** (network, disk): fixed unit (KB/s, MB/s, GB/s) or automatic, decimals, two lines or one line, arrows on/off. With both directions the graph draws **two curves on one scale** – download / read in the graph color, upload / write as a line in a second color.
- **Clock / date / week formats:** presets or your own pattern – `HH:mm:ss`, `h:mm tt`, `ddd dd.MM.`, `d. MMM`, `'Wk' ww` … (HH/H hour, hh/h 12 h, mm minute, ss second, tt AM/PM, d/dd day, ddd/dddd weekday, M/MM/MMM/MMMM month, yy/yyyy year, ww week, 'text' literal). Weekday and month names follow the language.
- **Graph:** area, line or bars; 30 s – 10 min; optional min/max marks.
- **Color levels:** yellow and red thresholds on background, text or graph, also "warn when below" (battery, free space). The settings show which value and unit is traced, e.g. "Color levels – Ping (ms)" or "– C: free space (GB)". Graph and color levels are only offered for sensors that have a number.
- **Mic check:** press the key → the microphone opens for 10 s and shows its live level, then closes again.
- **VPN status** works with **any VPN** (Proton, WireGuard, OpenVPN, Windows VPN …): it checks whether internet traffic is routed through a tunnel adapter. Optionally enter your fixed public IP – then a check every 2 min warns with **"IP leak?"** if the VPN is on but your own IP is still visible.
- **Two sensors on one key** *(experimental)*: caption, bar and value for two number sensors.

## Appearance

Every key can be styled individually:

- Icon and caption on/off, own caption text, any installed font, bold, icon size, line width
- Background solid or gradient, icon and text color, separate colors for the "off" state of toggles
- **Font sizes** for caption, value and detail line:
  - *Auto* – fills the key
  - *Auto with min / max* – adapts, but stays within your limits
  - *Fixed* – always X px
  - *Stable* – sized for the widest expected value, so "0 B/s" and "12.4 MB/s" use the same size and nothing jumps (default for monitor values)

To reuse a look, duplicate a key in OpenDeck and change the sensor.

Settings apply immediately; the **Save** button at the bottom of the settings panel stores and applies them explicitly.

## System load & laptops

The plugin is light: with a typical deck it uses well under 1 % of one CPU core and about 15–30 MB RAM (private memory; its Go heap is capped). Check it yourself with the *Load* sensor – "This plugin" (all its keys run in one process) or "OpenDeck total" (OpenDeck, its window and all plugin processes, found via the process tree – WebView2 of other apps is not counted).

What costs the most:

- **Top processes, GPU usage / VRAM, process count** query every running process. They are therefore sampled at most every 2 s – use 2–5 s, especially on several keys.
- **Many graphs at "every second":** every change redraws the key and OpenDeck sends it to the device. An open OpenDeck window also redraws – minimized it is cheaper.
- **Mic check** opens the microphone only for 10 s after a press.
- **Public IP / VPN leak check** makes one small web request every few minutes.

Built in to save power:

- Nothing is sampled or redrawn while Windows is **locked**.
- Keys on pages that are not shown are not sampled.
- No PowerShell polling: VPN profiles are read from the Windows phonebook file, the VPN status from the network route. PowerShell runs only when you press *Eject USB*.

**Laptop users:** frequent updates keep waking the CPU, which costs some battery time. On battery prefer intervals of 5–10 s, avoid top-process / GPU sensors at short intervals and turn off graphs you don't need. *Keep awake* prevents sleep – use its auto-off.

## Known limits

- **Wi-Fi signal:** on Windows 11 24H2+ the exact value needs location permission; otherwise it is estimated from the signal bars (bars × 20 %).
- **Mic check:** Windows only reports a level while the mic is open, so the mic icon appears in the taskbar during the 10 s.
- **Mute microphone** mutes the device system-wide. Teams / Discord won't show their own mute icon, but nobody hears you.
- **Shutdown timer:** if the timer is cancelled outside the plugin (`shutdown /a`), the key keeps counting down.
- **VPN action** switches Windows VPN profiles only. Third-party clients (Proton etc.) can't be switched from outside, but the *VPN status* sensor detects them.
- **Kill window:** apps running as administrator can't be closed without admin rights.
- **GPU usage** can differ slightly from Task Manager (3D engines are summed).
- Windows 10 / 11 only.

Problems? The log is at `%TEMP%\opendeck-winutils.log`.

## Build

Requires Go ≥ 1.22. No CGO, so it cross-compiles from any OS.

```powershell
# Windows
.\build.ps1
```

```sh
# Linux / macOS
./build.sh
```

Both write `com.stramerb.winutils.sdPlugin/winutils.exe`. To regenerate `manifest.json`, `de.json` and the icons: `go run ./tools/genicons com.stramerb.winutils.sdPlugin`.

**Releases:** pushing a tag like `v1.0.0` runs the GitHub Actions workflow, which builds the plugin and attaches `com.stramerb.winutils.sdPlugin.zip` to the release.

### Project layout

```
plugin/                  Go backend (Windows only)
  main.go                WebSocket event loop, key state, background cache, lock pause
  actions.go             all actions, long press, key views
  sysmon.go              system monitor sensors, time formats, graphs, levels
  pdh.go                 performance counters (English paths → any Windows language)
  audio.go               Core Audio: mute, volume, device name, mic level
  winrt.go               Bluetooth / Wi-Fi radios, hotspot, network profile, clipboard history
  netinfo.go             ping, IPs, Wi-Fi signal, VPN route detection, VPN profiles
  winapi.go              other Win32 calls, process / session info
  i18n.go                English / German texts
internal/render/         draws the 144×144 keys (icons, text, tables, bars, graphs)
tools/genicons/          generates manifest.json, de.json and the static icons
tools/preview/           renders docs/preview.png
com.stramerb.winutils.sdPlugin/
  manifest.json, de.json, icons/, ui/inspector.html (+ sdpi-components.js)
```

## Credits

- Icons: [Lucide](https://lucide.dev) (ISC license)
- Settings UI: [sdpi-components](https://sdpi-components.dev) (MIT)
- Go libraries: gorilla/websocket, fogleman/gg, srwiley/oksvg + rasterx, golang.org/x/image and x/sys

## License

MIT – see [LICENSE](LICENSE).
