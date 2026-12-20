package main

import (
	"errors"

	"whynet/internal/inspect"
	"whynet/internal/probe"
)

// Select from a completed recording, without issuing another recording,
// checking a server or rewriting the original comparison.
func (a *App) SelectLibraryGame(id string) (*AppView, error) {
	t := a.texts()
	if !a.begin() {
		return nil, errors.New(t.UI["busy"])
	}
	defer a.end()
	a.mu.Lock()
	last, v, prev := a.lastApp, a.appVerdict, a.prevApp
	a.mu.Unlock()
	if last == nil || last.Library == nil || last.Activity == nil || !probe.ValidSteamID(id) {
		return nil, errors.New(t.App["library_invalid"])
	}
	library, artwork := last.Library.Select(a.ctx, id)
	if library == nil || artwork == nil || a.ctx.Err() != nil {
		return nil, errors.New(t.App["library_failed"])
	}
	next, activity := *last, *last.Activity
	activity.Library, activity.Artwork = library, artwork
	next.Activity = &activity
	next.Combined = inspect.LibraryTimeline(last.Combined, library)
	a.mu.Lock()
	a.lastApp = &next
	a.mu.Unlock()
	return a.appView(&next, v, prev), nil
}
