//go:build windows

package main

import (
	"errors"
	"math"
	"strings"
	"unsafe"
)

// Core Audio (MMDevice API). All functions must run on the COM thread (com.Do).

var (
	clsidMMDeviceEnumerator = guid("{BCDE0395-E52F-467C-8E3D-C4579291692E}")
	iidIMMDeviceEnumerator  = guid("{A95664D2-9614-4F35-A746-DE8DB63617E6}")
	iidIAudioEndpointVolume = guid("{5CDF2C82-841E-4546-9722-0CF74078229A}")
	iidIAudioMeterInfo      = guid("{C02216F6-8C67-4B5B-9D00-D008E73E0064}")
	iidIAudioClient         = guid("{1CB9AD4C-DBFA-4C32-B178-C2F568A703B2}")
)

const (
	eRender  = 0
	eCapture = 1

	roleConsole        = 0
	roleCommunications = 2
)

var mmEnum uintptr

func enumerator() (uintptr, error) {
	if mmEnum != 0 {
		return mmEnum, nil
	}
	e, err := coCreate(clsidMMDeviceEnumerator, iidIMMDeviceEnumerator)
	if err != nil {
		return 0, err
	}
	mmEnum = e
	return e, nil
}

func defaultDevice(flow, role int) (uintptr, error) {
	e, err := enumerator()
	if err != nil {
		return 0, err
	}
	var dev uintptr
	if err := hr(vcall(e, 4, uintptr(flow), uintptr(role), ptr(&dev))); err != nil {
		return 0, errors.New("no device")
	}
	return dev, nil
}

func deviceID(dev uintptr) string {
	var p uintptr
	if hr(vcall(dev, 5, ptr(&p))) != nil {
		return ""
	}
	defer coFree(p)
	return wstr(p)
}

// endpointVolume returns IAudioEndpointVolume of the default device of flow/role.
func endpointVolume(flow, role int) (uintptr, error) {
	dev, err := defaultDevice(flow, role)
	if err != nil {
		return 0, err
	}
	defer release(dev)
	var out uintptr
	if err := hr(vcall(dev, 3, ptr(iidIAudioEndpointVolume), 0x17, 0, ptr(&out))); err != nil {
		return 0, err
	}
	return out, nil
}

func getMute(flow int) (bool, error) {
	v, err := endpointVolume(flow, roleConsole)
	if err != nil {
		return false, err
	}
	defer release(v)
	var b int32
	if err := hr(vcall(v, 15, ptr(&b))); err != nil {
		return false, err
	}
	return b != 0, nil
}

// setMute mutes the default console device and, if different, the default communications device.
func setMute(flow int, mute bool) error {
	var b uintptr
	if mute {
		b = 1
	}
	var firstErr error
	seen := map[string]bool{}
	for _, role := range []int{roleConsole, roleCommunications} {
		dev, err := defaultDevice(flow, role)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		id := deviceID(dev)
		if seen[id] {
			release(dev)
			continue
		}
		seen[id] = true
		var v uintptr
		err = hr(vcall(dev, 3, ptr(iidIAudioEndpointVolume), 0x17, 0, ptr(&v)))
		release(dev)
		if err == nil {
			err = hr(vcall(v, 14, b, 0))
			release(v)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func getVolume() (float64, error) {
	v, err := endpointVolume(eRender, roleConsole)
	if err != nil {
		return 0, err
	}
	defer release(v)
	var f float32
	if err := hr(vcall(v, 9, ptr(&f))); err != nil {
		return 0, err
	}
	return float64(f), nil
}

// setVolume sets the master volume (0…1). The float goes in XMM1; Go's
// syscall trampoline mirrors the first four integer args into XMM0-3.
func setVolume(f float64) error {
	v, err := endpointVolume(eRender, roleConsole)
	if err != nil {
		return err
	}
	defer release(v)
	f = math.Max(0, math.Min(1, f))
	return hr(vcall(v, 7, uintptr(math.Float32bits(float32(f))), 0))
}

var pkeyFriendlyName = struct {
	fmtid [16]byte
	pid   uint32
}{}

func init() {
	g := guid("{A45C254E-DF1C-4EFD-8020-67D146A850E0}")
	pkeyFriendlyName.fmtid = *(*[16]byte)(unsafe.Pointer(g))
	pkeyFriendlyName.pid = 14
}

func deviceName(flow int) (string, error) {
	dev, err := defaultDevice(flow, roleConsole)
	if err != nil {
		return "", err
	}
	defer release(dev)
	var store uintptr
	if err := hr(vcall(dev, 4, 0 /*STGM_READ*/, ptr(&store))); err != nil {
		return "", err
	}
	defer release(store)
	var pv [24]byte
	if err := hr(vcall(store, 5, ptr(&pkeyFriendlyName), ptr(&pv))); err != nil {
		return "", err
	}
	defer pPropVariantClear.Call(ptr(&pv))
	if *(*uint16)(unsafe.Pointer(&pv[0])) != 31 { // VT_LPWSTR
		return "", errors.New("no name")
	}
	return strings.TrimSpace(wstr(*(*uintptr)(unsafe.Pointer(&pv[8])))), nil
}

// ---------- microphone level ----------

// The peak meter of a capture device only moves while a stream is open, so
// a shared-mode capture stream is kept open while a mic-level key is visible.
var mic struct {
	id            string
	client, meter uintptr
}

func micLevel() (float64, error) {
	dev, err := defaultDevice(eCapture, roleConsole)
	if err != nil {
		micClose()
		return 0, err
	}
	defer release(dev)
	if id := deviceID(dev); id != mic.id || mic.meter == 0 {
		micClose()
		if err := hr(vcall(dev, 3, ptr(iidIAudioMeterInfo), 0x17, 0, ptr(&mic.meter))); err != nil {
			return 0, err
		}
		if hr(vcall(dev, 3, ptr(iidIAudioClient), 0x17, 0, ptr(&mic.client))) == nil {
			var fmtPtr uintptr
			if hr(vcall(mic.client, 8, ptr(&fmtPtr))) == nil {
				vcall(mic.client, 3, 0 /*shared*/, 0, 10_000_000 /*1 s*/, 0, fmtPtr, 0)
				coFree(fmtPtr)
				vcall(mic.client, 10) // Start
			}
		}
		mic.id = id
	}
	var peak float32
	if err := hr(vcall(mic.meter, 3, ptr(&peak))); err != nil {
		micClose()
		return 0, err
	}
	return float64(peak), nil
}

func micClose() {
	if mic.client != 0 {
		vcall(mic.client, 11) // Stop
		release(mic.client)
	}
	release(mic.meter)
	mic.client, mic.meter, mic.id = 0, 0, ""
}
