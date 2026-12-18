//go:build windows

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	pIcmpCreateFile     = iphlpapi.NewProc("IcmpCreateFile")
	pIcmpSendEcho       = iphlpapi.NewProc("IcmpSendEcho")
	pIcmpCloseHandle    = iphlpapi.NewProc("IcmpCloseHandle")
	wlanapi             = windows.NewLazySystemDLL("wlanapi.dll")
	pWlanOpenHandle     = wlanapi.NewProc("WlanOpenHandle")
	pWlanCloseHandle    = wlanapi.NewProc("WlanCloseHandle")
	pWlanEnumInterfaces = wlanapi.NewProc("WlanEnumInterfaces")
	pWlanQueryInterface = wlanapi.NewProc("WlanQueryInterface")
	pWlanFreeMemory     = wlanapi.NewProc("WlanFreeMemory")
)

// ping sends one ICMP echo (no admin rights needed) and returns the round-trip time.
func ping(host string) (time.Duration, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if err != nil || len(ips) == 0 {
		return 0, errors.New("unknown host")
	}
	ip4 := ips[0].To4()
	addr := uint32(ip4[0]) | uint32(ip4[1])<<8 | uint32(ip4[2])<<16 | uint32(ip4[3])<<24
	h, _, _ := pIcmpCreateFile.Call()
	if h == uintptr(windows.InvalidHandle) {
		return 0, errors.New("ICMP unavailable")
	}
	defer pIcmpCloseHandle.Call(h)
	data := []byte("opendeck-winutils")
	reply := make([]byte, 256)
	n, _, _ := pIcmpSendEcho.Call(h, uintptr(addr), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
		uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), 2000)
	if n == 0 {
		return 0, errors.New("timeout")
	}
	status := *(*uint32)(unsafe.Pointer(&reply[4]))
	rtt := *(*uint32)(unsafe.Pointer(&reply[8]))
	if status != 0 {
		return 0, errors.New("no reply")
	}
	return time.Duration(rtt) * time.Millisecond, nil
}

// localIP returns the address used for outgoing traffic (no packet is sent).
func localIP() (string, error) {
	c, err := net.Dial("udp", "1.1.1.1:80")
	if err != nil {
		return "", errors.New("offline")
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String(), nil
}

func publicIP() (string, error) {
	cl := http.Client{Timeout: 6 * time.Second}
	resp, err := cl.Get("https://api.ipify.org")
	if err != nil {
		return "", errors.New("offline")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil || resp.StatusCode != 200 {
		return "", errors.New("error")
	}
	return strings.TrimSpace(string(b)), nil
}

// wifiSignal returns the signal quality (0-100) of the connected WLAN interface.
// Windows 11 24H2+ may refuse this without location permission → fall back to signal bars.
func wifiSignal() (int, error) {
	if q, err := wlanQuality(); err == nil {
		return q, nil
	}
	var bars int
	var err error
	com.Do(func() { bars, err = wlanBars() })
	if err != nil {
		return 0, err
	}
	return bars * 20, nil
}

func wlanQuality() (int, error) {
	if pWlanOpenHandle.Find() != nil {
		return 0, errors.New("no WLAN service")
	}
	var ver uint32
	var h uintptr
	if r, _, _ := pWlanOpenHandle.Call(2, 0, ptr(&ver), ptr(&h)); r != 0 {
		return 0, errors.New("no WLAN service")
	}
	defer pWlanCloseHandle.Call(h, 0)
	var list uintptr
	if r, _, _ := pWlanEnumInterfaces.Call(h, 0, ptr(&list)); r != 0 || list == 0 {
		return 0, errors.New("no Wi-Fi")
	}
	defer pWlanFreeMemory.Call(list)
	n := *(*uint32)(unsafe.Pointer(list))
	const infoSize = 16 + 512 + 4 // GUID + description + state
	for i := uint32(0); i < n; i++ {
		info := list + 8 + uintptr(i)*infoSize
		if *(*uint32)(unsafe.Pointer(info + 16 + 512)) != 1 { // wlan_interface_state_connected
			continue
		}
		var size uint32
		var data uintptr
		r, _, _ := pWlanQueryInterface.Call(h, info, 7 /*current_connection*/, 0, ptr(&size), ptr(&data), 0)
		if r != 0 || data == 0 {
			return 0, errors.New("access denied")
		}
		q := *(*uint32)(unsafe.Pointer(data + 576)) // wlanAssociationAttributes.wlanSignalQuality
		pWlanFreeMemory.Call(data)
		return int(q), nil
	}
	return 0, errors.New("not connected")
}

// ---------- adapters / default route (VPN detection without PowerShell) ----------

type adapterInfo struct {
	index      uint32
	name, desc string
	ifType     uint32
	up         bool
}

func adapters() ([]adapterInfo, error) {
	size := uint32(16 * 1024)
	for i := 0; i < 3; i++ {
		buf := make([]byte, size)
		aa := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, 0x2|0x4|0x8 /*skip anycast, multicast, dns*/, 0, aa, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW {
			continue
		}
		if err != nil {
			return nil, err
		}
		var out []adapterInfo
		for a := aa; a != nil; a = a.Next {
			idx := a.IfIndex
			if idx == 0 {
				idx = a.Ipv6IfIndex
			}
			out = append(out, adapterInfo{index: idx, name: windows.UTF16PtrToString(a.FriendlyName),
				desc: windows.UTF16PtrToString(a.Description), ifType: a.IfType, up: a.OperStatus == 1})
		}
		return out, nil
	}
	return nil, errors.New("adapters")
}

var vpnWords = []string{"wireguard", "wintun", "tap-", "tap ", "vpn", "proton", "openvpn", "nordlynx", "mullvad", "surfshark", "expressvpn", "cisco anyconnect", "fortinet", "zerotier"}

func isVPNAdapter(a adapterInfo) bool {
	switch a.ifType {
	case 23, 53, 131: // PPP, proprietary virtual, tunnel
		if !strings.Contains(strings.ToLower(a.desc), "hyper-v") {
			return true
		}
	}
	s := strings.ToLower(a.name + " " + a.desc)
	for _, w := range vpnWords {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

type routeInfo struct {
	vpn  bool
	name string
}

// defaultRoute reports which adapter carries internet traffic and whether it is a VPN tunnel.
func defaultRoute() (routeInfo, error) {
	var idx uint32
	if err := windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: [4]byte{1, 1, 1, 1}}, &idx); err != nil {
		return routeInfo{}, errors.New("offline")
	}
	list, err := adapters()
	if err != nil {
		return routeInfo{}, err
	}
	for _, a := range list {
		if a.index == idx {
			return routeInfo{vpn: isVPNAdapter(a), name: a.name}, nil
		}
	}
	return routeInfo{}, errors.New("unknown route")
}

// ---------- Windows VPN profiles (phonebook files, no PowerShell) ----------

func vpnProfiles() []string {
	seen := map[string]bool{}
	var out []string
	for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("ProgramData")} {
		b, err := os.ReadFile(filepath.Join(base, "Microsoft", "Network", "Connections", "Pbk", "rasphone.pbk"))
		if err != nil {
			continue
		}
		txt := string(b)
		if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE { // UTF-16 LE
			u := make([]uint16, (len(b)-2)/2)
			for i := range u {
				u[i] = uint16(b[2+2*i]) | uint16(b[3+2*i])<<8
			}
			txt = windows.UTF16ToString(u)
		}
		for _, line := range strings.Split(txt, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
				n := line[1 : len(line)-1]
				if n != "" && !seen[strings.ToLower(n)] {
					seen[strings.ToLower(n)] = true
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// vpnUp: a connected Windows VPN profile shows up as an adapter with the profile's name.
func vpnUp(name string) bool {
	v, _, ok := cached("adapters", 2*time.Second, func() (any, error) { return adapters() })
	if !ok {
		return false
	}
	for _, a := range v.([]adapterInfo) {
		if a.up && strings.EqualFold(a.name, name) {
			return true
		}
	}
	return false
}

func vpnConnect(name string, connect bool) error {
	args := []string{name}
	if !connect {
		args = append(args, "/disconnect")
	}
	if _, err := runHidden(45*time.Second, system32("rasdial.exe"), args...); err != nil {
		if connect { // credentials needed → show the Windows dialog
			return shellOpen(system32("rasphone.exe"), `-d "`+name+`"`)
		}
		return err
	}
	return nil
}
