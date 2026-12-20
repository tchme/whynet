package health

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"whynet/internal/localfile"
	"whynet/internal/probe"
)

// A reference is comparison data, never a set of commands or a repair plan.
// Human-readable DNS values are confined to the local view and protected file.
type setting struct {
	Value string   `json:"value"`
	Items []string `json:"items,omitempty"`
	Local string   `json:"local,omitempty"`
}
type reference struct {
	Version int                `json:"version"`
	At      time.Time          `json:"at"`
	Fields  map[string]setting `json:"fields"`
}
type SettingChange struct {
	Key      string `json:"key"`
	Before   string `json:"before,omitempty"`
	After    string `json:"after,omitempty"`
	Added    int    `json:"added,omitempty"`
	Removed  int    `json:"removed,omitempty"`
	Updated  bool   `json:"updated"`
	OldLabel string `json:"-"`
	NewLabel string `json:"-"`
}
type Comparison struct {
	At          time.Time       `json:"at"`
	Changes     []SettingChange `json:"changes"`
	Unavailable []string        `json:"unavailable,omitempty"`
}

var configKeys = []string{"adapter", "link_mbps", "dns", "proxy", "proxy_pac", "winhttp", "vpn", "gateways", "routes", "mtu", "rss", "autotuning", "hosts"}

const maxReference = 2 << 20

var errReference = errors.New("baseline unavailable or changed")

func stamp(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func routing(ctx context.Context) []string {
	ch := make(chan []string, 1)
	go func() {
		defer close(ch)
		defer func() { recover() }()
		var table *windows.MibIpForwardTable2
		if windows.GetIpForwardTable2(windows.AF_UNSPEC, &table) != nil || table == nil {
			return
		}
		defer windows.FreeMibTable(unsafe.Pointer(table))
		if table.NumEntries > 8192 {
			return
		}
		rows := []string{}
		for _, x := range table.Rows() {
			if x.Loopback == 0 {
				// Do not fingerprint the age or remaining lease of a route.
				rows = append(rows, stamp(fmt.Sprint(x.InterfaceLuid, "|", x.DestinationPrefix, "|", x.NextHop, "|", x.Metric)))
			}
		}
		ch <- rows
	}()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
	case <-time.After(time.Second):
	}
	return nil
}

func captureReference(r *Result, all []probe.Adapter, markers probe.Markers, routes []string) *reference {
	f := r.Facts()
	fields := map[string]setting{}
	set := func(key string, items []string) {
		slices.Sort(items)
		items = slices.Compact(items)
		fields[key] = setting{Value: strconv.Itoa(len(items)), Items: items}
	}
	for _, key := range []string{"link_mbps", "mtu", "rss", "autotuning"} {
		if value := f["health."+key]; value != "" && value != "unknown" && value != "0" {
			fields[key] = setting{Value: value}
		}
	}
	if kind := f["health.adapter"]; kind != "" {
		var vpn, gates, dns []string
		var addresses []string
		for _, a := range all {
			if markers.IsVPN(a) {
				vpn = append(vpn, stamp(a.GUID))
			}
			for _, g := range a.Gateways {
				gates = append(gates, stamp(a.GUID+"|"+g))
			}
			for i, ip := range a.DNS {
				dns = append(dns, stamp(fmt.Sprintf("%s|%d|%s", a.GUID, i, ip)))
				if !slices.Contains(addresses, ip) {
					addresses = append(addresses, ip)
				}
			}
		}
		set("vpn", vpn)
		set("gateways", gates)
		set("dns", dns)
		ds := fields["dns"]
		ds.Local = strings.Join(addresses, ", ")
		fields["dns"] = ds
		v := setting{Value: kind}
		for _, a := range r.adapters {
			if len(a.Gateways) > 0 {
				v.Items = []string{stamp(a.GUID)}
				break
			}
		}
		fields["adapter"] = v
	}
	if routes != nil {
		set("routes", routes)
	}
	for _, k := range []string{"proxy", "proxy_pac", "winhttp"} {
		state := f["health."+k]
		if state == "" || state == "unknown" {
			continue
		}
		addr := f["health."+k+"_server"]
		if k == "proxy_pac" {
			addr = f["health.proxy_pac_url"]
		}
		if k == "proxy" {
			if inet, ok := r.Evidence("health_proxy", "inet").(map[string]any); ok && inet["enabled"] == true {
				state = "on"
			}
		}
		item := setting{Value: "off"}
		if addr != "" || state == "on" {
			item = setting{Value: "on", Items: []string{stamp(addr)}}
		}
		fields[k] = item
	}
	if f["health.hosts"] == "ok" && r.ActiveHostLines != nil && len(r.ActiveHostLines) <= 12000 {
		var lines []string
		for line := range r.ActiveHostLines {
			entry, _, _ := strings.Cut(line, "#")
			lines = append(lines, stamp(strings.ToLower(strings.Join(strings.Fields(entry), " "))))
		}
		set("hosts", lines)
	}
	return &reference{Version: 1, At: r.Started, Fields: fields}
}

func difference(old, now *reference) *Comparison {
	if old == nil || now == nil {
		return nil
	}
	d := &Comparison{At: old.At}
	for _, k := range configKeys {
		a, ok := old.Fields[k]
		b, valid := now.Fields[k]
		if !ok || !valid {
			d.Unavailable = append(d.Unavailable, k)
			continue
		}
		x := SettingChange{Key: k, Before: a.Value, After: b.Value, OldLabel: a.Local, NewLabel: b.Local}
		for _, v := range b.Items {
			if _, present := slices.BinarySearch(a.Items, v); !present {
				x.Added++
			}
		}
		for _, v := range a.Items {
			if _, present := slices.BinarySearch(b.Items, v); !present {
				x.Removed++
			}
		}
		x.Updated = x.Before != x.After || x.Added+x.Removed > 0
		if x.Updated {
			d.Changes = append(d.Changes, x)
		}
	}
	return d
}

// Only the current Windows user's data protection context can open the file.
// No interactive fallback, machine scope or plaintext backup.
func referenceData(b []byte, protect bool) ([]byte, error) {
	if len(b) == 0 || len(b) > maxReference {
		return nil, errReference
	}
	in := windows.DataBlob{Data: &b[0], Size: uint32(len(b))}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil || out.Data == nil {
		return nil, errReference
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	if out.Size == 0 || out.Size > maxReference {
		return nil, errReference
	}
	return slices.Clone(unsafe.Slice(out.Data, out.Size)), nil
}

func readReference(path string) (*reference, string, error) {
	if path == "" {
		return nil, "", errReference
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", errReference
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxReference+1))
	if err != nil || len(b) > maxReference {
		return nil, "", errReference
	}
	version := stamp(string(b))
	plain, err := referenceData(b, false)
	if err != nil {
		return nil, version, err
	}
	var ref reference
	if json.Unmarshal(plain, &ref) != nil || ref.Version != 1 || ref.At.IsZero() || len(ref.Fields) == 0 {
		return nil, version, errReference
	}
	return &ref, version, nil
}

func (r *Result) CompareReference(path string) {
	old, rev, err := readReference(path)
	r.referenceVersion = rev
	r.ReferenceError = err != nil
	r.Comparison = difference(old, r.current)
}

func (r *Result) CanSaveReference() bool {
	return r != nil && r.current != nil && !r.ReferenceError && len(r.current.Fields) > 0 && !r.current.At.IsZero()
}
func (r *Result) CanDeleteReference() bool { return r != nil && r.referenceVersion != "" }

// A stale window may neither overwrite nor delete a newer reference.
func (r *Result) ChangeReference(path string, save bool) error {
	if path == "" {
		return errReference
	}
	if save {
		if !r.CanSaveReference() {
			return errReference
		}
		return localfile.Update(path, func() ([]byte, error) {
			_, rev, err := readReference(path)
			if err != nil || rev != r.referenceVersion {
				return nil, errReference
			}
			raw, err := json.Marshal(r.current)
			if err != nil {
				return nil, err
			}
			return referenceData(raw, true)
		})
	}
	if !r.CanDeleteReference() {
		return errReference
	}
	release, err := localfile.Lock(path + ".lock")
	if err != nil {
		return err
	}
	defer release()
	_, rev, _ := readReference(path)
	if rev == "" || rev != r.referenceVersion {
		return errReference
	}
	return os.Remove(path)
}
