package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"whynet/internal/probe"
	"whynet/locales"
)

// The person's own browser record (HAR): read it, then compare it with whynet's check of the same site.

const maxHAR = 200 << 20 // a record with page contents can be big; the sanitized copy is small

// HARInfo is what the window shows once a record is read, before comparing.
type HARInfo struct {
	Site     string `json:"site"` // "" when the person cancelled the file dialog
	Page     string `json:"page"` // normalized address used for a fresh check
	Requests int    `json:"requests"`
	Recheck  bool   `json:"recheck"` // the last check was of another site, or there was none: it runs first
}

// ReadHAR reads a record pasted into the window.
func (a *App) ReadHAR(text string) (HARInfo, error) {
	if len(text) > maxHAR {
		return HARInfo{}, errors.New(a.texts().UI["own_big"])
	}
	return a.readHAR([]byte(text))
}

// PasteHAR reads a record from the clipboard.
func (a *App) PasteHAR() (HARInfo, error) {
	text, err := runtime.ClipboardGetText(a.ctx)
	if err != nil {
		return HARInfo{}, err
	}
	return a.ReadHAR(text)
}

// ReadHARFile reads a record saved as a file, dropped on the window or picked.
func (a *App) ReadHARFile(path string) (HARInfo, error) {
	tx := a.texts()
	f, err := os.Open(path)
	if err != nil {
		return HARInfo{}, errors.New(tx.UI["own_unreadable"])
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return HARInfo{}, errors.New(tx.UI["own_unreadable"])
	}
	if st.Size() > maxHAR {
		return HARInfo{}, errors.New(tx.UI["own_big"])
	}
	// Reserve space for ReadFrom's final EOF check and the byte that detects an oversized file.
	var data bytes.Buffer
	data.Grow(int(st.Size()) + bytes.MinRead + 1)
	if _, err := data.ReadFrom(io.LimitReader(f, maxHAR+1)); err != nil {
		return HARInfo{}, errors.New(tx.UI["own_unreadable"])
	}
	if data.Len() > maxHAR {
		return HARInfo{}, errors.New(tx.UI["own_big"])
	}
	return a.readHAR(data.Bytes())
}

// PickHAR asks for a record file.
func (a *App) PickHAR() (HARInfo, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: a.texts().UI["own_pick"],
		Filters: []runtime.FileFilter{{DisplayName: "HAR (*.har, *.json, *.txt)", Pattern: "*.har;*.json;*.txt"}}})
	if err != nil || path == "" {
		return HARInfo{}, err
	}
	return a.ReadHARFile(path)
}

func (a *App) readHAR(b []byte) (HARInfo, error) {
	tx := a.texts()
	rec, err := probe.ParseHAR(b, a.markers)
	switch {
	case errors.Is(err, probe.ErrHARPages):
		return HARInfo{}, errors.New(tx.UI["own_pages"])
	case errors.Is(err, probe.ErrOneRequest):
		return HARInfo{}, errors.New(tx.UI["own_one"])
	case errors.Is(err, probe.ErrFewRequests):
		return HARInfo{}, errors.New(tx.UI["own_few"])
	case errors.Is(err, probe.ErrEmptyHAR):
		return HARInfo{}, errors.New(tx.UI["own_empty"])
	case err != nil:
		return HARInfo{}, errors.New(tx.UI["own_not"])
	}
	page, err := probe.HARPage(rec.PageURL)
	if err != nil {
		return HARInfo{}, errors.New(tx.UI["own_unsupported_page"])
	}
	rec.PageURL = page
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ownRec = rec
	return HARInfo{Site: rec.Site, Page: page, Requests: rec.Requests, Recheck: !hasPage(a.last, page)}, nil
}

// CompareHAR adds the latest record to a check of the same page.
func (a *App) CompareHAR() (*CheckView, error) {
	return a.compareHAR(func(site string) (*probe.Result, error) {
		return a.collectSite(site, probe.DefaultEnv(a.markers), 2*time.Minute)
	})
}

func hasPage(res *probe.Result, page string) bool {
	if res == nil {
		return false
	}
	previous, err := probe.HARPage(res.Input)
	return err == nil && previous == page
}

func (a *App) compareHAR(check func(string) (*probe.Result, error)) (*CheckView, error) {
	tx := a.texts()
	if !a.begin() {
		return nil, errors.New(tx.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	rec, last := a.ownRec, a.last
	a.mu.Unlock()
	if rec == nil {
		return nil, errors.New(tx.UI["own_not"])
	}
	if !hasPage(last, rec.PageURL) {
		var err error
		last, err = check(rec.PageURL)
		if err != nil {
			return nil, err
		}
	}
	res := *last
	res.Steps = slices.DeleteFunc(slices.Clone(last.Steps), func(s probe.Step) bool { return s.ID == "own" })
	record := *rec
	record.Files = make([]*probe.OwnFile, len(rec.Files))
	for i, file := range rec.Files {
		fileCopy := *file
		record.Files[i] = &fileCopy
	}
	step := probe.OwnStep(&record, &res)
	probe.CompareOwnTransfer(a.ctx, probe.DefaultEnv(a.markers), &record, &step)
	res.Steps = append(res.Steps, step)
	return a.finishSite(&res), nil
}

// OwnView is the record's table in "Details".
type OwnView struct {
	Requests int      `json:"requests"`
	Blocked  int      `json:"blocked"` // stopped by the browser itself, ads included
	Failed   int      `json:"failed"`  // network errors, no answer, server errors (ads excluded)
	Late     int      `json:"late"`
	ShownMs  int64    `json:"shown_ms"`
	Rows     []OwnRow `json:"rows"`
	MoreAds  int      `json:"more_ads"` // ad rows left out of Rows
}

// OwnRow is one file of the record against whynet's view of it.
type OwnRow struct {
	File     string `json:"file"`
	Kind     string `json:"kind"`
	Ms       int64  `json:"ms"`
	What     string `json:"what"`   // what happened in the person's browser
	Whynet   string `json:"whynet"` // what whynet's browser saw
	WhynetOK bool   `json:"whynet_ok"`
	Site     bool   `json:"site"` // a page's own server stopped by the browser: the likely culprit
	Ad       bool   `json:"ad"`
}

const maxOwnRows, maxAdRows = 15, 3

func (a *App) ownView(res *probe.Result) *OwnView {
	tx := a.texts()
	var rec *probe.OwnRecord
	for _, s := range res.Steps {
		if r, ok := s.Evidence["record"].(*probe.OwnRecord); ok {
			rec = r
		}
	}
	if rec == nil {
		return nil
	}
	ui := tx.UI
	v := &OwnView{Requests: rec.Requests, ShownMs: rec.ShownMs}
	ads := 0
	for _, f := range rec.Files {
		switch {
		case f.What == "blocked":
			v.Blocked++
		case f.Ad:
		case f.What == "late":
			v.Late++
		default:
			v.Failed++
		}
		if f.Ad {
			if ads++; ads > maxAdRows {
				v.MoreAds++
				continue
			}
		} else if len(v.Rows)-min(ads, maxAdRows) >= maxOwnRows {
			continue
		}
		row := OwnRow{File: f.URL, Kind: tx.Kinds[f.Kind], Ms: f.Ms, Ad: f.Ad, Site: f.What == "blocked" && !f.Ad}
		switch f.What {
		case "blocked":
			row.What = ui["own_blocked"]
		case "none":
			row.What = ui["own_none"]
		case "late":
			row.What = tx.Phases[f.Phase]
		default:
			row.What = f.Error
		}
		switch w := f.Whynet; {
		case w == nil:
			row.Whynet = ui["own_wh_none"]
		case w.File && w.OK:
			row.Whynet, row.WhynetOK = locales.Fill(ui["own_wh_ok"], map[string]string{"s": strconv.FormatFloat(float64(w.Ms)/1000, 'f', 1, 64)}), true
		case w.File:
			row.Whynet = ui["own_wh_fail"]
		case w.OK:
			row.Whynet, row.WhynetOK = locales.Fill(ui["own_wh_server"], map[string]string{"ok": strconv.Itoa(w.Loaded), "n": strconv.Itoa(w.Requests)}), true
		default:
			row.Whynet = ui["own_wh_server_fail"]
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}
