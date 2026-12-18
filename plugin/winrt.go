//go:build windows

package main

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var radioMu, netMu sync.Mutex

// WinRT features. All functions must run on a COM thread (com.Do / comSlow.Do).

var (
	iidIRadioStatics              = guid("{5FB6A12E-67CB-46AE-AAE9-65919F86EFF4}")
	iidINetworkInformationStatics = guid("{5074F851-950D-4165-9C15-365619481EEA}")
	iidIConnectionProfile2        = guid("{E2045145-4C9F-400C-9150-7EC7D6E2888A}")
	iidITetheringManagerStatics2  = guid("{5B235412-35F0-49E7-9B08-16D278FBAA42}")
	iidIClipboardStatics2         = guid("{D2AC1B6A-D29F-554B-B303-F0452345FE02}")
)

const (
	radioWiFi      = 1
	radioBluetooth = 3

	radioOn  = 1
	radioOff = 2
)

// ---------- radios (Bluetooth / WLAN) ----------

type radioCache struct {
	statics uintptr
	radios  []uintptr
	at      time.Time
}

func (rc *radioCache) list() ([]uintptr, error) {
	if rc.statics == 0 {
		s, err := activationFactory("Windows.Devices.Radios.Radio", iidIRadioStatics)
		if err != nil {
			return nil, err
		}
		rc.statics = s
		var op uintptr
		if hr(vcall(s, 9, ptr(&op))) == nil { // RequestAccessAsync
			var status int32
			asyncResult(op, 5*time.Second, ptr(&status))
		}
	}
	if len(rc.radios) > 0 && time.Since(rc.at) < time.Minute {
		return rc.radios, nil
	}
	for _, r := range rc.radios {
		release(r)
	}
	rc.radios = nil
	var op uintptr
	if err := hr(vcall(rc.statics, 6, ptr(&op))); err != nil { // GetRadiosAsync
		return nil, err
	}
	var vec uintptr
	if err := asyncResult(op, 5*time.Second, ptr(&vec)); err != nil {
		return nil, err
	}
	defer release(vec)
	var n uint32
	vcall(vec, 7, ptr(&n))
	for i := uint32(0); i < n; i++ {
		var r uintptr
		if hr(vcall(vec, 6, uintptr(i), ptr(&r))) == nil && r != 0 {
			rc.radios = append(rc.radios, r)
		}
	}
	rc.at = time.Now()
	return rc.radios, nil
}

var radios radioCache

func radiosOf(kind int32) ([]uintptr, error) {
	all, err := radios.list()
	if err != nil {
		return nil, err
	}
	var out []uintptr
	for _, r := range all {
		var k int32
		if hr(vcall(r, 11, ptr(&k))) == nil && k == kind {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil, errNotFound
	}
	return out, nil
}

var errNotFound = errors.New("not present")

// radioIsOn reports whether any radio of that kind is on.
func radioIsOn(kind int32) (bool, error) {
	radioMu.Lock()
	defer radioMu.Unlock()
	rs, err := radiosOf(kind)
	if err != nil {
		return false, err
	}
	for _, r := range rs {
		var st int32
		if hr(vcall(r, 9, ptr(&st))) == nil && st == radioOn {
			return true, nil
		}
	}
	return false, nil
}

func setRadio(kind int32, on bool) error {
	radioMu.Lock()
	defer radioMu.Unlock()
	radios.at = time.Time{} // re-enumerate (adapters may have appeared)
	rs, err := radiosOf(kind)
	if err != nil {
		return err
	}
	state := int32(radioOff)
	if on {
		state = radioOn
	}
	for _, r := range rs {
		var op uintptr
		if err := hr(vcall(r, 6, uintptr(state), ptr(&op))); err != nil { // SetStateAsync
			return err
		}
		var access int32
		if err := asyncResult(op, 8*time.Second, ptr(&access)); err != nil {
			return err
		}
		if access != 1 {
			return fmt.Errorf("access denied (%d)", access)
		}
	}
	return nil
}

// ---------- network profile ----------

var netStatics uintptr

func internetProfile() (uintptr, error) {
	netMu.Lock()
	defer netMu.Unlock()
	if netStatics == 0 {
		s, err := activationFactory("Windows.Networking.Connectivity.NetworkInformation", iidINetworkInformationStatics)
		if err != nil {
			return 0, err
		}
		netStatics = s
	}
	var p uintptr
	if err := hr(vcall(netStatics, 7, ptr(&p))); err != nil {
		return 0, err
	}
	if p == 0 {
		return 0, errors.New("offline")
	}
	return p, nil
}

// connectivity: 0 none, 1 local, 2 constrained, 3 internet
func connectivity() int32 {
	p, err := internetProfile()
	if err != nil {
		return 0
	}
	defer release(p)
	var lvl int32
	vcall(p, 7, ptr(&lvl))
	return lvl
}

// wlanBars returns the signal bars (0-5) of the current WLAN profile.
func wlanBars() (int, error) {
	p, err := internetProfile()
	if err != nil {
		return 0, err
	}
	defer release(p)
	p2, err := qi(p, iidIConnectionProfile2)
	if err != nil {
		return 0, err
	}
	defer release(p2)
	var isWlan byte
	vcall(p2, 7, ptr(&isWlan))
	if isWlan == 0 {
		return 0, errors.New("no Wi-Fi")
	}
	var ref uintptr
	if err := hr(vcall(p2, 11, ptr(&ref))); err != nil || ref == 0 {
		return 0, errors.New("no signal")
	}
	defer release(ref)
	var bars byte
	vcall(ref, 6, ptr(&bars))
	return int(bars), nil
}

// ---------- mobile hotspot ----------

var tetherStatics uintptr

func tetherManager() (uintptr, error) {
	netMu.Lock()
	if tetherStatics == 0 {
		s, err := activationFactory("Windows.Networking.NetworkOperators.NetworkOperatorTetheringManager", iidITetheringManagerStatics2)
		if err != nil {
			netMu.Unlock()
			return 0, err
		}
		tetherStatics = s
	}
	netMu.Unlock()
	p, err := internetProfile()
	if err != nil {
		return 0, errors.New("no internet connection")
	}
	defer release(p)
	var m uintptr
	if err := hr(vcall(tetherStatics, 7, p, ptr(&m))); err != nil { // CreateFromConnectionProfile
		return 0, err
	}
	return m, nil
}

// hotspotState: 0 unknown, 1 on, 2 off, 3 in transition
func hotspotState() (state int32, clients uint32, err error) {
	m, err := tetherManager()
	if err != nil {
		return 0, 0, err
	}
	defer release(m)
	vcall(m, 8, ptr(&state))
	vcall(m, 7, ptr(&clients))
	return state, clients, nil
}

func setHotspot(on bool) error {
	m, err := tetherManager()
	if err != nil {
		return err
	}
	defer release(m)
	slot := 12 // StopTetheringAsync
	if on {
		slot = 11 // StartTetheringAsync
	}
	var op uintptr
	if err := hr(vcall(m, slot, ptr(&op))); err != nil {
		return err
	}
	var res uintptr
	if err := asyncResult(op, 20*time.Second, ptr(&res)); err != nil {
		return err
	}
	defer release(res)
	var status int32
	vcall(res, 6, ptr(&status))
	if status != 0 {
		var h uintptr
		vcall(res, 7, ptr(&h))
		msg := hstringValue(h)
		freeHString(h)
		if msg == "" {
			msg = fmt.Sprintf("status %d", status)
		}
		return errors.New(msg)
	}
	return nil
}

// ---------- clipboard history ----------

func clearClipboardHistory() error {
	s, err := activationFactory("Windows.ApplicationModel.DataTransfer.Clipboard", iidIClipboardStatics2)
	if err != nil {
		return err
	}
	defer release(s)
	var ok byte
	return hr(vcall(s, 7, ptr(&ok)))
}
