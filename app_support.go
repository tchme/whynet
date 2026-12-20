package main

import (
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"os"
	"whynet/internal/report"
)

func (a *App) SupportLetter(kind string) (*report.Letter, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.texts()
	var letter *report.Letter
	switch kind {
	case "live":
		letter = report.GameLetter(t, a.lastLive)
	case "monitor":
		letter = report.MonitorLetter(t, a.tools[kind].data)
	}
	if letter == nil {
		return nil, errors.New(t.UI["no_report"])
	}
	return letter, nil
}
func (a *App) SaveSupport(kind string) (string, error) {
	l, err := a.SupportLetter(kind)
	if err != nil {
		return "", err
	}
	t := a.texts()
	html, err := l.HTML()
	if err != nil {
		return "", errors.New(t.Tools["letter_failed"])
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title: t.Tools["letter_save"], DefaultFilename: l.Filename, Filters: []runtime.FileFilter{{DisplayName: "HTML (*.html)", Pattern: "*.html"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err = os.WriteFile(path, []byte(html), 0600); err != nil {
		return "", errors.New(t.Tools["letter_failed"])
	}
	return path, nil
}
