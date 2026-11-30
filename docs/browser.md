# Browser views

A Browser view shows a web page inside a workspace, next to its sessions. Create one
from the workspace **+** menu (**Browser**) or the command bar (**New Browser**). Each
view has its own back and forward history, and the sidebar lists it under the
workspace's sessions with the page title and host. Right-click a view, or press
Shift-F10, to open it in your browser, copy its address, reorder or close it.

The address field takes `localhost:3000`, `127.0.0.1:8080/path`, a host name or a full
`http://` or `https://` address. Local and private network hosts default to HTTP,
others to HTTPS. ⌘L (Ctrl+L) focuses the address and ⌘R (Ctrl+R) reloads while focus
is in Orchestra; once you click into the page, the page receives your keys.

## How pages are embedded

Wails 2 has one webview per window, and many sites forbid framing, so Browser views do
not use iframes. Each view is a separate native webview placed over the area Orchestra
reserves for it: WKWebView on macOS, WebKitWebView in a GtkOverlay on Linux.

- Pages run in their own web content process with no Orchestra scripts or message
  handlers, so they cannot reach Orchestra's bindings, files or sessions, and their
  navigation cannot replace the app.
- Only `http`, `https` and `about:blank` load. Other schemes, such as `mailto:` or custom
  app links, and files the page cannot display show a notice with **Open Externally**.
  Links to `file:` addresses from web pages are blocked by WebKit.
- Pages cannot open windows. A link that targets a new window, a user-initiated
  `window.open` or ⌘-click (Ctrl-click) opens a new Browser view without an opener, so
  sign-in flows that report back to their opener window do not complete; use **Open in
  External Browser** for those.
- Browser views do not start agents or type into sessions.

The native page always draws above the app, so it hides while a dialog, menu, the
command bar or a notice overlaps it, and shows again when it closes.

## Storage

All Browser views share one ephemeral website data store, separate from Orchestra's own
and from your browsers. Cookies, local storage and caches last until Orchestra quits.
Orchestra saves each view's entry, title and last address in its workspace state, and
loads that address again when you open the view after restarting; the page's own state
is not restored. After a failed load, the saved address stays on the last page the view
showed, or on the address you entered when no page has loaded yet.

## Limitations

- No downloads, DevTools, extensions, saved passwords or browser profile.
- JavaScript alerts and confirmations appear as app sheets on macOS and WebKit dialogs
  on Linux.
- Not available in the visual preview (`?preview=1`), which cannot embed pages.
