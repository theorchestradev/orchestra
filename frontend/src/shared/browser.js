// Browser views show pages in a native webview placed over the rectangle the frontend reserves.
// The native view always draws above the page, so it hides while anything floats over it.

export function browserHost(url) {
  try {
    const address = new URL(url)
    return address.protocol === 'file:' ? decodeURIComponent(address.pathname.split('/').pop()) : address.host
  } catch {
    return ''
  }
}

// The sidebar and command bar name a view after its page, else its host.
export const browserLabel = (b, live) => live?.title || b?.title || browserHost(live?.url || b?.url) || 'New Browser'

// Elements that float above content: dialogs, menus, popovers and notices.
export const overlaySelector =
  '.modal-backdrop, [role="menu"], [role="dialog"], [role="listbox"]:not(.browser-view *), .error-toast, .local-main-notice'

export const overlaps = (a, b) =>
  a.width > 0 &&
  a.height > 0 &&
  b.width > 0 &&
  b.height > 0 &&
  a.left < b.right &&
  b.left < a.right &&
  a.top < b.bottom &&
  b.top < a.bottom

// Whether any visible element in `elements` overlaps `rect`.
export function covered(rect, elements) {
  for (const element of elements) {
    if (overlaps(rect, element.getBoundingClientRect())) return true
  }
  return false
}

// Rounded so sub-pixel layout changes do not move the native view.
export const frameOf = (r) => ({
  x: Math.round(r.left),
  y: Math.round(r.top),
  width: Math.max(0, Math.round(r.width)),
  height: Math.max(0, Math.round(r.height)),
})
export const sameFrame = (a, b) =>
  Boolean(a && b) && a.x === b.x && a.y === b.y && a.width === b.width && a.height === b.height

// Applies a native view event to the live state the frontend keeps for each view.
export function browserEvent(states, e) {
  const current = states[e.id] || {}
  const live = {
    url: e.url || current.url || '',
    title: e.title,
    loading: e.loading,
    canGoBack: e.canGoBack,
    canGoForward: e.canGoForward,
    progress: e.progress,
    error: current.error,
    notice: current.notice,
  }
  if (e.kind === 'state') {
    // A new load clears the previous failure.
    if (e.loading && !current.loading) live.error = null
  } else if (e.kind === 'error') {
    live.error = { message: e.message || 'The page could not be loaded.', url: e.url || current.url || '' }
    live.url = current.url || e.url
  } else if (e.kind === 'unsupported' || e.kind === 'download') {
    live.notice = { kind: e.kind, url: e.url }
    live.url = current.url || ''
  } else return current
  states[e.id] = live
  return live
}

export function noticeText(notice) {
  if (!notice) return ''
  return notice.kind === 'download'
    ? 'Browser views do not download files.'
    : 'Browser views open only http and https addresses.'
}
