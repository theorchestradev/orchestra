// Package browser hosts the native webviews of workspace Browser views. Wails 2 has one webview
// per window, so each Browser view is a separate platform webview (WKWebView on macOS,
// WebKitWebView on Linux) placed over the rectangle the frontend reserves for it.
//
// Pages never share the app webview's process, scripts or message handlers, so they cannot reach
// Wails bindings, and their navigation cannot replace the app shell. All views share one
// ephemeral website data store, separate from the app's, which is discarded when the app quits.
// Only http, https and about:blank load; other schemes, popups and downloads are reported to the
// frontend, which offers to open them in a new Browser view or an external app.
package browser

import "sync"

// Event reports a change in a view. Kind is:
//   - "state": URL, Title, Loading, CanGoBack, CanGoForward and Progress changed;
//   - "error": the page failed to load; Message explains why and URL is the failed address;
//   - "unsupported": the page tried to open URL, whose scheme Browser views do not load;
//   - "download": URL is a file the view cannot display;
//   - "popup": the page asked to open URL in a new window.
type Event struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"`
	URL          string  `json:"url"`
	Title        string  `json:"title"`
	Message      string  `json:"message,omitempty"`
	Loading      bool    `json:"loading"`
	CanGoBack    bool    `json:"canGoBack"`
	CanGoForward bool    `json:"canGoForward"`
	Progress     float64 `json:"progress"`
}

// Rect is a view's frame in CSS pixels from the top-left of the window's content.
type Rect struct {
	X, Y, Width, Height float64
}

var (
	events   = make(chan Event, 1024)
	start    sync.Once
	handlerM sync.Mutex
	handler  func(Event)
)

// SetHandler receives events in order, on a goroutine of its own so platform callbacks never
// wait for the app.
func SetHandler(fn func(Event)) {
	handlerM.Lock()
	handler = fn
	handlerM.Unlock()
	start.Do(func() {
		go func() {
			for e := range events {
				handlerM.Lock()
				fn := handler
				handlerM.Unlock()
				if fn != nil {
					fn(e)
				}
			}
		}()
	})
}

// emit is called on the platform's UI thread, which must never block.
func emit(e Event) {
	select {
	case events <- e:
	default:
	}
}

// Supported reports whether this platform can embed Browser views.
func Supported() bool { return supported }

// Show creates the view on first use, loading address, then places it at rect and shows it.
// Later calls only move and show it, so the loaded page is kept.
func Show(id, address string, rect Rect) { show(id, address, rect) }

// Hide hides the view and keeps its page loaded.
func Hide(id string) { hide(id) }

// Close destroys the view and its page.
func Close(id string) { closeView(id) }

// Navigate loads address, which the caller has already validated as HTTP(S).
func Navigate(id, address string) { command(id, "navigate", address) }

func ToggleDevTools(id string) { command(id, "toggleDevTools", "") }
func Back(id string)           { command(id, "back", "") }
func Forward(id string)        { command(id, "forward", "") }
func Reload(id string)         { command(id, "reload", "") }
func Stop(id string)           { command(id, "stop", "") }

// Focus gives the page keyboard focus.
func Focus(id string) { command(id, "focus", "") }
