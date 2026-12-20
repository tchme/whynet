// Package inspect gathers measurements for the three standalone tools.
package inspect

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type JournalEntry struct {
	At        time.Time `json:"at"`
	Source    string    `json:"source"`
	ID        uint16    `json:"event_id"`
	Kind      string    `json:"kind"`
	AfterWake bool      `json:"within_2m_after_wake,omitempty"`
}
type Journal struct {
	Hours    int               `json:"hours"`
	Coverage map[string]string `json:"coverage"`
	Entries  []JournalEntry    `json:"entries"`
}
type logSource struct {
	key, channel, provider string
	codes                  map[uint16]string
}

// The XPath, provider and channel always come from this fixed list. Windows
// filters device events by network class before returning event handles.
var logSources = []logSource{
	{"network", "Microsoft-Windows-NetworkProfile/Operational", "Microsoft-Windows-NetworkProfile", map[uint16]string{10000: "connected", 10001: "disconnected"}},
	{"wifi", "Microsoft-Windows-WLAN-AutoConfig/Operational", "Microsoft-Windows-WLAN-AutoConfig", map[uint16]string{8001: "wifi_on", 8002: "wifi_failed", 8003: "wifi_off"}},
	{"dhcp", "Microsoft-Windows-Dhcp-Client/Admin", "Microsoft-Windows-Dhcp-Client", map[uint16]string{1001: "lease_missing", 1002: "lease_denied", 1003: "renew_failed", 1005: "conflict", 1006: "ip_failed"}},
	{"ndis", "System", "Microsoft-Windows-NDIS", map[uint16]string{10400: "reset"}},
	{"adapter", "Microsoft-Windows-Kernel-PnP/Configuration", "Microsoft-Windows-Kernel-PnP", map[uint16]string{410: "started", 411: "start_error"}},
	{"sleep", "System", "Microsoft-Windows-Kernel-Power", map[uint16]string{42: "sleep"}},
	{"wake", "System", "Microsoft-Windows-Power-Troubleshooter", map[uint16]string{1: "wake"}},
	{"dns", "System", "Microsoft-Windows-DNS-Client", map[uint16]string{1014: "dns_timeout"}},
}

func (src logSource) filter(hours int) string {
	var terms []string
	for id := range src.codes {
		terms = append(terms, "EventID="+strconv.Itoa(int(id)))
	}
	slices.Sort(terms)
	where := "System[Provider[@Name='" + src.provider + "'] and (" + strings.Join(terms, " or ") + ") and TimeCreated[timediff(@SystemTime) <= " + strconv.Itoa(hours*3600000) + "]]"
	if src.key == "adapter" {
		where += " and EventData[Data[@Name='ClassGuid']='{4d36e972-e325-11ce-bfc1-08002be10318}']"
	}
	return "*[" + where + "]"
}

var (
	eventDLL   = windows.NewLazySystemDLL("wevtapi.dll")
	evtQuery   = eventDLL.NewProc("EvtQuery")
	evtNext    = eventDLL.NewProc("EvtNext")
	evtClose   = eventDLL.NewProc("EvtClose")
	evtContext = eventDLL.NewProc("EvtCreateRenderContext")
	evtRender  = eventDLL.NewProc("EvtRender")
)

// EVT_VARIANT is a union followed by two DWORDs. Render system properties
// only. Never request event text, device names, network names or user data.
type evtValue struct {
	bits        uint64
	count, kind uint32
}

func logHeader(renderer, handle uintptr, src logSource) (JournalEntry, bool) {
	defer evtClose.Call(handle)
	var values [256]evtValue
	var bytes, count uint32
	ok, _, _ := evtRender.Call(renderer, handle, 0, unsafe.Sizeof(values), uintptr(unsafe.Pointer(&values)), uintptr(unsafe.Pointer(&bytes)), uintptr(unsafe.Pointer(&count)))
	if ok == 0 || count <= 8 || values[2].kind != 6 || values[8].kind != 17 {
		return JournalEntry{}, false
	}
	id := uint16(values[2].bits)
	ft := values[8].bits
	when := windows.Filetime{LowDateTime: uint32(ft), HighDateTime: uint32(ft >> 32)}
	row := JournalEntry{At: time.Unix(0, when.Nanoseconds()), Source: src.key, ID: id, Kind: src.codes[id]}
	return row, row.Kind != ""
}

type logRead struct {
	entries []JournalEntry
	state   string
}

func readLog(ctx context.Context, src logSource, hours int) (r logRead) {
	r.state = "unavailable"
	// The query handle is valid on its creating thread only.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path, _ := windows.UTF16PtrFromString(src.channel)
	where, _ := windows.UTF16PtrFromString(src.filter(hours))
	query, _, err := evtQuery.Call(0, uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(where)), 0x201) // channel, newest first
	if query == 0 {
		if err == windows.ERROR_ACCESS_DENIED {
			r.state = "denied"
		}
		return
	}
	defer evtClose.Call(query)
	renderer, _, _ := evtContext.Call(0, 0, 1) // EvtRenderContextSystem
	if renderer == 0 {
		return
	}
	defer evtClose.Call(renderer)
	r.state = "partial"
	clean := true
	for range 65 {
		if ctx.Err() != nil {
			return
		}
		var handle uintptr
		var n uint32
		ok, _, err := evtNext.Call(query, 1, uintptr(unsafe.Pointer(&handle)), 200, 0, uintptr(unsafe.Pointer(&n)))
		if ok == 0 || n != 1 {
			if err == windows.ERROR_NO_MORE_ITEMS && clean {
				r.state = "ok"
			}
			return
		}
		if len(r.entries) == 64 {
			evtClose.Call(handle)
			r.state = "limit"
			return
		}
		if row, valid := logHeader(renderer, handle, src); valid {
			r.entries = append(r.entries, row)
		} else {
			clean = false
		}
	}
	return
}

type logReader func(context.Context, logSource, int) logRead

func readJournal(ctx context.Context, at time.Time, hours int, read logReader) *Journal {
	j := &Journal{Hours: hours, Coverage: map[string]string{}}
	type reply struct {
		key  string
		data logRead
	}
	responses := make(chan reply, len(logSources))
	from := at.Add(-time.Duration(hours) * time.Hour)
	for _, src := range logSources {
		j.Coverage[src.key] = "timeout"
		go func() {
			r := logRead{state: "unavailable"}
			defer func() { recover(); responses <- reply{src.key, r} }()
			r = read(ctx, src, hours)
		}()
	}
collect:
	for range logSources {
		select {
		case <-ctx.Done():
			break collect
		case res := <-responses:
			j.Coverage[res.key] = res.data.state
			for _, row := range res.data.entries {
				if !row.At.Before(from) && !row.At.After(at) {
					j.Entries = append(j.Entries, row)
				}
			}
		}
	}
	slices.SortFunc(j.Entries, func(a, b JournalEntry) int {
		if a.At.Equal(b.At) {
			return strings.Compare(a.Kind, b.Kind)
		}
		return a.At.Compare(b.At)
	})
	var wake time.Time
	for i := range j.Entries {
		e := &j.Entries[i]
		switch e.Kind {
		case "wake":
			wake = e.At
		case "sleep":
			wake = time.Time{}
		default:
			e.AfterWake = !wake.IsZero() && e.At.Sub(wake) <= 2*time.Minute
		}
	}
	return j
}

func (j *Journal) facts() map[string]string {
	f := map[string]string{"log.entries": fmt.Sprint(len(j.Entries))}
	for _, state := range j.Coverage {
		if state != "ok" {
			f["log.partial"] = "true"
		}
	}
	for _, e := range j.Entries {
		f["log."+e.Kind] = "true"
		if e.Source == "dhcp" {
			f["log.dhcp"] = "true"
		}
		switch e.Kind {
		case "wifi_off", "wifi_failed", "disconnected":
			f["log.detached"] = "true"
			if e.AfterWake {
				f["log.after_wake"] = "true"
			}
		}
	}
	return f
}
