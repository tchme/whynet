package probe

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// GetProcessIoCounters also counts network and pipe traffic. Keep physical
// disk throughput separate and always label it as system-wide.
var (
	pdhDLL       = windows.NewLazySystemDLL("pdh.dll")
	openQuery    = pdhDLL.NewProc("PdhOpenQueryW")
	addCounter   = pdhDLL.NewProc("PdhAddEnglishCounterW")
	collectQuery = pdhDLL.NewProc("PdhCollectQueryData")
	getCounter   = pdhDLL.NewProc("PdhGetFormattedCounterValue")
	closeQuery   = pdhDLL.NewProc("PdhCloseQuery")
)

type diskQuery struct {
	tried    bool
	query    uintptr
	counters [3]uintptr
}

func (d *diskQuery) open() {
	d.tried = true
	if openQuery.Find() != nil || addCounter.Find() != nil {
		return
	}
	if status, _, _ := openQuery.Call(0, 0, uintptr(unsafe.Pointer(&d.query))); status != 0 {
		d.query = 0
		return
	}
	for i, path := range []string{`\PhysicalDisk(_Total)\Disk Read Bytes/sec`, `\PhysicalDisk(_Total)\Disk Write Bytes/sec`, `\PhysicalDisk(_Total)\% Idle Time`} {
		key, _ := windows.UTF16PtrFromString(path)
		if status, _, _ := addCounter.Call(d.query, uintptr(unsafe.Pointer(key)), 0, uintptr(unsafe.Pointer(&d.counters[i]))); status != 0 {
			if i == 2 {
				d.counters[i] = 0
				continue
			} // busy time is optional
			d.close()
			return
		}
	}
}

func (d *diskQuery) read() *DiskRate {
	if !d.tried {
		d.open()
	}
	if d.query == 0 {
		return nil
	}
	if status, _, _ := collectQuery.Call(d.query); status != 0 {
		return nil
	}
	result := [3]int64{0, 0, -1}
	for i, handle := range d.counters {
		if handle == 0 {
			continue
		}
		const large = 0x400 // PDH_FMT_LARGE
		var value struct {
			Status, Padding uint32
			Bytes           int64
		}
		if status, _, _ := getCounter.Call(handle, large, 0, uintptr(unsafe.Pointer(&value))); status != 0 || value.Status > 1 || value.Bytes < 0 {
			if i == 2 {
				continue
			}
			return nil // rate counters need two samples
		}
		result[i] = value.Bytes
	}
	r := &DiskRate{Read: result[0], Write: result[1]}
	if result[2] >= 0 {
		busy := max(0, 100-int(result[2]))
		r.Busy = &busy
	}
	return r
}

func (d *diskQuery) close() {
	if d.query != 0 {
		closeQuery.Call(d.query)
		d.query = 0
	}
}
