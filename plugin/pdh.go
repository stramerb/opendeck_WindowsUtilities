//go:build windows

package main

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Performance counters via PDH. English counter paths work on every UI language.
// Counters are added on first use and the query is sampled once per second
// while any counter was read during the last 15 s.

var (
	pdhDLL                       = windows.NewLazySystemDLL("pdh.dll")
	pPdhOpenQueryW               = pdhDLL.NewProc("PdhOpenQueryW")
	pPdhAddEnglishCounterW       = pdhDLL.NewProc("PdhAddEnglishCounterW")
	pPdhCollectQueryData         = pdhDLL.NewProc("PdhCollectQueryData")
	pPdhGetFormattedCounterValue = pdhDLL.NewProc("PdhGetFormattedCounterValue")
	pPdhGetFormattedCounterArray = pdhDLL.NewProc("PdhGetFormattedCounterArrayW")
	pPdhGetRawCounterArray       = pdhDLL.NewProc("PdhGetRawCounterArrayW")
)

const (
	pdhFmtDouble = 0x00000200
	pdhFmtNoCap  = 0x00008000
	pdhMoreData  = 0x800007D2
)

type pdhItem struct {
	Name  string
	Value float64
}

type pdhCollector struct {
	mu       sync.Mutex
	query    uintptr
	counters map[string]uintptr
	lastUse  time.Time
	failed   map[string]bool
}

var pdh = &pdhCollector{counters: map[string]uintptr{}, failed: map[string]bool{}}

func (p *pdhCollector) loop() {
	for range time.Tick(time.Second) {
		p.mu.Lock()
		if p.query != 0 && time.Since(p.lastUse) < 15*time.Second {
			pPdhCollectQueryData.Call(p.query)
		}
		p.mu.Unlock()
	}
}

// counter returns the handle for path, adding it on first use. Caller holds p.mu.
func (p *pdhCollector) counter(path string) uintptr {
	p.lastUse = time.Now()
	if c, ok := p.counters[path]; ok {
		return c
	}
	if p.failed[path] {
		return 0
	}
	if p.query == 0 {
		if r, _, _ := pPdhOpenQueryW.Call(0, 0, ptr(&p.query)); r != 0 {
			p.query = 0
			return 0
		}
	}
	var c uintptr
	if r, _, _ := pPdhAddEnglishCounterW.Call(p.query, uintptr(unsafe.Pointer(u16(path))), 0, ptr(&c)); r != 0 {
		p.failed[path] = true
		return 0
	}
	p.counters[path] = c
	pPdhCollectQueryData.Call(p.query) // first sample; rates need a second one
	return c
}

// Value returns a single formatted counter value.
func (p *pdhCollector) Value(path string, noCap bool) (float64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.counter(path)
	if c == 0 {
		return 0, false
	}
	var v struct {
		status uint32
		_      uint32
		value  float64
	}
	f := uintptr(pdhFmtDouble)
	if noCap {
		f |= pdhFmtNoCap
	}
	if r, _, _ := pPdhGetFormattedCounterValue.Call(c, f, 0, ptr(&v)); r != 0 || v.status > 1 {
		return 0, false
	}
	return v.value, true
}

// Array returns all instances of a wildcard counter.
func (p *pdhCollector) Array(path string, noCap bool) ([]pdhItem, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.counter(path)
	if c == 0 {
		return nil, false
	}
	f := uintptr(pdhFmtDouble)
	if noCap {
		f |= pdhFmtNoCap
	}
	var size, count uint32
	r, _, _ := pPdhGetFormattedCounterArray.Call(c, f, ptr(&size), ptr(&count), 0)
	if uint32(r) != pdhMoreData || size == 0 {
		return nil, false
	}
	buf := make([]byte, size)
	if r, _, _ := pPdhGetFormattedCounterArray.Call(c, f, ptr(&size), ptr(&count), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return nil, false
	}
	const itemSize = 24 // LPWSTR name + PDH_FMT_COUNTERVALUE (status, pad, double)
	out := make([]pdhItem, 0, count)
	for i := uint32(0); i < count; i++ {
		base := unsafe.Pointer(&buf[i*itemSize])
		status := *(*uint32)(unsafe.Add(base, 8))
		if status > 1 {
			continue
		}
		name := windows.UTF16PtrToString(*(**uint16)(base))
		out = append(out, pdhItem{Name: name, Value: *(*float64)(unsafe.Add(base, 16))})
	}
	return out, true
}

// RawSum adds up the raw (cumulative) values of all instances of a wildcard counter.
func (p *pdhCollector) RawSum(path string) (int64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.counter(path)
	if c == 0 {
		return 0, false
	}
	var size, count uint32
	r, _, _ := pPdhGetRawCounterArray.Call(c, ptr(&size), ptr(&count), 0)
	if uint32(r) != pdhMoreData || size == 0 {
		return 0, false
	}
	buf := make([]byte, size)
	if r, _, _ := pPdhGetRawCounterArray.Call(c, ptr(&size), ptr(&count), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return 0, false
	}
	const itemSize = 48 // LPWSTR name + PDH_RAW_COUNTER (40 bytes)
	var sum int64
	for i := uint32(0); i < count; i++ {
		base := unsafe.Pointer(&buf[i*itemSize])
		if *(*uint32)(unsafe.Add(base, 8)) > 1 {
			continue
		}
		sum += *(*int64)(unsafe.Add(base, 24)) // FirstValue
	}
	return sum, true
}

// Sum adds all instances of a wildcard counter.
func (p *pdhCollector) Sum(path string) (float64, bool) {
	items, ok := p.Array(path, true)
	if !ok {
		return 0, false
	}
	s := 0.0
	for _, it := range items {
		s += it.Value
	}
	return s, true
}

var instSuffix = regexp.MustCompile(`#\d+$`)

// Grouped sums process instances by name (chrome, chrome#1 … → chrome), skipping _Total/Idle.
func (p *pdhCollector) Grouped(path string) (map[string]float64, bool) {
	items, ok := p.Array(path, true)
	if !ok {
		return nil, false
	}
	out := map[string]float64{}
	for _, it := range items {
		n := instSuffix.ReplaceAllString(it.Name, "")
		if n == "_Total" || n == "Idle" || strings.EqualFold(n, "Memory Compression") {
			continue
		}
		out[n] += it.Value
	}
	return out, true
}
