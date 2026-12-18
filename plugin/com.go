//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Minimal COM / WinRT plumbing: raw vtable calls, HSTRINGs, activation factories and async polling.
// Interface layouts were checked against the windows-rs (0.58) bindings.

var (
	ole32   = windows.NewLazySystemDLL("ole32.dll")
	combase = windows.NewLazySystemDLL("combase.dll")

	pCoInitializeEx            = ole32.NewProc("CoInitializeEx")
	pCoCreateInstance          = ole32.NewProc("CoCreateInstance")
	pCoTaskMemFree             = ole32.NewProc("CoTaskMemFree")
	pPropVariantClear          = ole32.NewProc("PropVariantClear")
	pRoInitialize              = combase.NewProc("RoInitialize")
	pRoGetActivationFactory    = combase.NewProc("RoGetActivationFactory")
	pWindowsCreateString       = combase.NewProc("WindowsCreateString")
	pWindowsDeleteString       = combase.NewProc("WindowsDeleteString")
	pWindowsGetStringRawBuffer = combase.NewProc("WindowsGetStringRawBuffer")
)

func guid(s string) *windows.GUID {
	g, err := windows.GUIDFromString(s)
	if err != nil {
		panic(err)
	}
	return &g
}

var iidIAsyncInfo = guid("{00000036-0000-0000-C000-000000000046}")

// comExec runs functions on one OS thread that stays in the multithreaded apartment.
type comExec struct{ ch chan func() }

func newComExec(name string) *comExec {
	e := &comExec{ch: make(chan func(), 16)}
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		pCoInitializeEx.Call(0, 0 /*COINIT_MULTITHREADED*/)
		pRoInitialize.Call(1 /*RO_INIT_MULTITHREADED*/)
		close(ready)
		for f := range e.ch {
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Printf("%s: panic: %v", name, r)
					}
				}()
				f()
			}()
		}
	}()
	<-ready
	return e
}

// Do runs f on the COM thread and waits for it.
func (e *comExec) Do(f func()) {
	done := make(chan struct{})
	e.ch <- func() { defer close(done); f() }
	<-done
}

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

// vcall calls method number slot of the COM object obj.
func vcall(obj uintptr, slot int, args ...uintptr) uintptr {
	if obj == 0 {
		return 0x80004003 // E_POINTER
	}
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func release(obj uintptr) {
	if obj != 0 {
		vcall(obj, 2)
	}
}

func hr(r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("HRESULT 0x%08X", uint32(r))
	}
	return nil
}

func qi(obj uintptr, iid *windows.GUID) (uintptr, error) {
	var out uintptr
	if err := hr(vcall(obj, 0, ptr(iid), ptr(&out))); err != nil {
		return 0, err
	}
	return out, nil
}

func coCreate(clsid, iid *windows.GUID) (uintptr, error) {
	var out uintptr
	r, _, _ := pCoCreateInstance.Call(ptr(clsid), 0, 0x17 /*CLSCTX_ALL*/, ptr(iid), ptr(&out))
	return out, hr(r)
}

func coFree(p uintptr) {
	if p != 0 {
		pCoTaskMemFree.Call(p)
	}
}

func wstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(unsafe.Pointer(p)))
}

// ---------- WinRT ----------

func newHString(s string) (uintptr, error) {
	u, _ := windows.UTF16FromString(s)
	var h uintptr
	r, _, _ := pWindowsCreateString.Call(ptr(&u[0]), uintptr(len(u)-1), ptr(&h))
	return h, hr(r)
}

func freeHString(h uintptr) {
	if h != 0 {
		pWindowsDeleteString.Call(h)
	}
}

func hstringValue(h uintptr) string {
	if h == 0 {
		return ""
	}
	var n uint32
	p, _, _ := pWindowsGetStringRawBuffer.Call(h, ptr(&n))
	if p == 0 || n == 0 {
		return ""
	}
	return windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(p)), n))
}

// activationFactory returns the statics interface iid of a runtime class.
func activationFactory(class string, iid *windows.GUID) (uintptr, error) {
	h, err := newHString(class)
	if err != nil {
		return 0, err
	}
	defer freeHString(h)
	var f uintptr
	r, _, _ := pRoGetActivationFactory.Call(h, ptr(iid), ptr(&f))
	if err := hr(r); err != nil {
		return 0, fmt.Errorf("%s: %w", class, err)
	}
	return f, nil
}

// await polls an IAsyncOperation / IAsyncAction until it is done.
func await(op uintptr, timeout time.Duration) error {
	info, err := qi(op, iidIAsyncInfo)
	if err != nil {
		return err
	}
	defer release(info)
	deadline := time.Now().Add(timeout)
	for {
		var status int32
		if err := hr(vcall(info, 7, ptr(&status))); err != nil {
			return err
		}
		switch status {
		case 1: // Completed
			return nil
		case 2:
			return errors.New("canceled")
		case 3:
			var code int32
			vcall(info, 8, ptr(&code))
			return fmt.Errorf("async error 0x%08X", uint32(code))
		}
		if time.Now().After(deadline) {
			vcall(info, 9) // Cancel
			return errors.New("timeout")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// asyncResult waits for op and calls GetResults (slot 8) into out.
func asyncResult(op uintptr, timeout time.Duration, out uintptr) error {
	defer release(op)
	if err := await(op, timeout); err != nil {
		return err
	}
	return hr(vcall(op, 8, out))
}
