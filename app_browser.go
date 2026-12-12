package main

import (
	"sync"

	"github.com/theorchestradev/orchestra/internal/browser"
	"github.com/theorchestradev/orchestra/internal/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Browser views: Store keeps their entries and last addresses; package browser owns the native
// webviews that show their pages. The frontend reserves each view's rectangle and reports it.

var browserViews = struct {
	sync.Mutex
	created map[string]bool
}{created: map[string]bool{}}

// startBrowsers forwards native view events to the frontend and records each page's address
// and title in Store, so they are restored after quitting.
func (a *App) startBrowsers() {
	browser.SetHandler(func(e browser.Event) {
		if a.store != nil {
			e.URL = a.store.BrowserDisplayURL(e.URL)
		}
		if e.Kind == "state" && e.URL != "" && a.store != nil {
			if err := a.store.SetBrowserPage(e.ID, e.URL, e.Title); err != nil {
				a.log.Debug("browser page not recorded", "error", err)
			}
		}
		runtime.EventsEmit(a.ctx, "browser", e)
	})
}

// BrowserSupported reports whether this platform can embed Browser views.
func (a *App) BrowserSupported() bool { return browser.Supported() }

// CreateBrowser adds a Browser view to the workspace and selects it.
func (a *App) CreateBrowser(workspaceID, address string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	state, _, err := a.store.CreateBrowser(workspaceID, address)
	return state, err
}

// CloseBrowser removes the Browser view and destroys its page.
func (a *App) CloseBrowser(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	state, err := a.store.CloseBrowser(id)
	a.pruneBrowsers()
	return state, err
}

func (a *App) MoveBrowser(id string, index int) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.MoveBrowser(id, index)
}

// pruneBrowsers destroys the native views whose entries are gone, such as those of a removed
// workspace.
func (a *App) pruneBrowsers() {
	if a.store == nil {
		return
	}
	saved := a.store.BrowserIDs()
	browserViews.Lock()
	defer browserViews.Unlock()
	for id := range browserViews.created {
		if !saved[id] {
			browser.Close(id)
			delete(browserViews.created, id)
		}
	}
}

// BrowserShow places the view at the rectangle the frontend reserves, in CSS pixels, creating it
// with its saved address on first use.
func (a *App) BrowserShow(id string, x, y, width, height float64) error {
	if err := a.ready(); err != nil {
		return err
	}
	address, err := a.browserURL(id)
	if err != nil {
		return err
	}
	browserViews.Lock()
	browserViews.created[id] = true
	browserViews.Unlock()
	browser.Show(id, address, browser.Rect{X: x, Y: y, Width: width, Height: height})
	return nil
}

// BrowserHide hides the view while another destination or an overlay covers it; its page stays loaded.
func (a *App) BrowserHide(id string) { browser.Hide(id) }

// BrowserNavigate loads what the user typed in the address field and returns the address loaded.
func (a *App) BrowserNavigate(id, input string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	address, err := core.NormalizeBrowserURL(input)
	if err != nil {
		return "", err
	}
	if _, err := a.browserURL(id); err != nil {
		return "", err
	}
	// The address is kept even when the page fails to load, so Retry and restarts reuse it.
	if err := a.store.SetBrowserPage(id, address, ""); err != nil {
		return "", err
	}
	browserViews.Lock()
	created := browserViews.created[id]
	browserViews.Unlock()
	if created {
		loaded, err := a.store.BrowserURL(id)
		if err != nil {
			return "", err
		}
		browser.Navigate(id, loaded)
	}
	return address, nil
}

func (a *App) BrowserToggleDevTools(id string) { browser.ToggleDevTools(id) }
func (a *App) BrowserBack(id string)           { browser.Back(id) }
func (a *App) BrowserForward(id string)        { browser.Forward(id) }
func (a *App) BrowserReload(id string)         { browser.Reload(id) }
func (a *App) BrowserStop(id string)           { browser.Stop(id) }
func (a *App) BrowserFocus(id string)          { browser.Focus(id) }

func (a *App) browserURL(id string) (string, error) { return a.store.BrowserURL(id) }
