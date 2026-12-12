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

Use **Toggle Developer Tools** beside the address field to open or close Web Inspector for the current page.

Local `.html` and `.htm` files also open in Browser views. Enter their absolute path
or `file:///` address. Orchestra serves the document and relative assets from its
directory through a temporary loopback server; the native view never reads `file:`
URLs directly. Hidden files, directory listings and symlinks escaping that directory
are refused. Parent-directory assets must be moved beside the document. Inline and
relative scripts run inside the isolated page. Reload after changing the files.
The file path is saved, so restoring the view creates a fresh preview URL.

## Opening from an agent

The browser CLI is independent of the agent: every local Orchestra session can
open a page, including agents without extra system-instruction flags and plain
terminal sessions. Agents that accept extra system instructions receive a short
browser note when a local session starts or resumes. The shared Orchestra skill
also advertises browser previews to every agent it is installed for. Both point
to `orchestra guide`, which explains:

```sh
orchestra browser open localhost:5173
orchestra browser open ./orchestra-outputs/report.html
```

The CLI uses the authenticated session broker and opens in the calling session's
workspace. An existing entry with the same address is selected again. Relative file
paths resolve from the CLI's current directory; files must stay in the session's
checkout after resolving symlinks. For localhost, start the dev server and wait for it
to respond first. Opening a page does not start the server or inspect its contents.
Browser automation, remote sessions and port forwarding are not provided by this command.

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
  Local documents opened explicitly by the user or CLI use the loopback preview above.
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

- No downloads, extensions, saved passwords or browser profile.
- JavaScript alerts and confirmations appear as app sheets on macOS and WebKit dialogs
  on Linux.
- Not available in the visual preview (`?preview=1`), which cannot embed pages.
