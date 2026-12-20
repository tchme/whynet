package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"

	"whynet/internal/report"
)

func (a *App) PickReport(slot int) (*report.ArchiveView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	w := a.texts().Tools
	if slot < 0 || slot > 1 {
		return nil, errors.New(w["archive_invalid"])
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: w["archive_pick"], Filters: []runtime.FileFilter{{DisplayName: "WhyNet (*.md)", Pattern: "*.md"}}})
	if err != nil {
		return nil, errors.New(w["archive_read"])
	}
	if path == "" {
		return nil, nil
	}
	return a.readPair(slot, []string{path})
}

func (a *App) OpenReports(slot int, paths []string) (*report.ArchiveView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	return a.readPair(slot, paths)
}

func (a *App) ClearReport(slot int) (*report.ArchiveView, error) {
	if slot < 0 || slot > 1 {
		return nil, errors.New(a.texts().Tools["archive_invalid"])
	}
	return a.editArchives(func() { a.archives[slot] = nil })
}

func (a *App) SwapReports() (*report.ArchiveView, error) {
	return a.editArchives(func() { a.archives[0], a.archives[1] = a.archives[1], a.archives[0] })
}

func (a *App) editArchives(edit func()) (*report.ArchiveView, error) {
	if !a.begin() {
		return nil, errors.New(a.texts().UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	defer a.mu.Unlock()
	edit()
	return report.ArchiveTable(a.archives, a.texts()), nil
}

// Publish both cards together. A failed drop must not replace either slot or
// give an abandoned reader a later opportunity to change the window.
func (a *App) readPair(slot int, paths []string) (*report.ArchiveView, error) {
	tx := a.texts()
	w := tx.Tools
	if slot < 0 || slot > 1 || len(paths) < 1 || len(paths) > 2-slot {
		return nil, errors.New(w["archive_count"])
	}
	type result struct {
		cards   [2]*report.Archive
		problem string
	}
	done := make(chan result, 1)
	go func() {
		var x result
		defer func() {
			if recover() != nil {
				x.problem = "archive_read"
			}
			done <- x
		}()
		for i, path := range paths {
			card, why := readLocalReport(path)
			if why != "" {
				x.problem = why
				return
			}
			x.cards[slot+i] = card
		}
	}()
	select {
	case x := <-done:
		if x.problem != "" {
			return nil, errors.New(w[x.problem])
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.closing() {
			return nil, errors.New(w["archive_read"])
		}
		for i, c := range x.cards {
			if c != nil {
				a.archives[i] = c
			}
		}
		return report.ArchiveTable(a.archives, tx), nil
	case <-time.After(8 * time.Second):
		return nil, errors.New(w["archive_read"])
	}
}

func readLocalReport(path string) (*report.Archive, string) {
	volume := filepath.VolumeName(path)
	if len(path) > 32767 || !filepath.IsAbs(path) || len(volume) != 2 || !strings.EqualFold(filepath.Ext(path), ".md") || !filepath.IsLocal(path[3:]) || strings.Contains(path[2:], ":") {
		return nil, "archive_read"
	}
	drive := volume + `\`
	p, err := windows.UTF16PtrFromString(drive)
	if err != nil {
		return nil, "archive_read"
	}
	switch windows.GetDriveType(p) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
	default:
		return nil, "archive_read"
	}
	root, err := os.OpenRoot(drive)
	if err != nil {
		return nil, "archive_read"
	}
	defer root.Close()
	f, err := root.Open(path[3:])
	if err != nil {
		return nil, "archive_read"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, "archive_read"
	}
	if st.Size() > report.MaxArchiveSize {
		return nil, "archive_big"
	}
	b, err := io.ReadAll(io.LimitReader(f, report.MaxArchiveSize+1))
	if err != nil {
		return nil, "archive_read"
	}
	if len(b) > report.MaxArchiveSize {
		return nil, "archive_big"
	}
	card, err := report.ParseArchive(b)
	if err != nil {
		return nil, "archive_invalid"
	}
	return card, ""
}
