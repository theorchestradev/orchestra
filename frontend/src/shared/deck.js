// Slides are the deck folder's HTML files, ordered by name.
export function deckSlides(entries = []) {
  return entries
    .filter((entry) => !entry.directory && /\.html?$/i.test(entry.name))
    .sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }))
}
// Slides are designed at 1920×1080 and scaled to fit the space around them.
export const slideWidth = 1920,
  slideHeight = 1080
export function slideScale(width, height, padding = 24) {
  return Math.max(0.05, Math.min((width - padding * 2) / slideWidth, (height - padding * 2) / slideHeight))
}
// Settings keep the same ranges: the terminal's share of a deck session and the thumbnail rail.
export const minDeckSplit = 0.2,
  maxDeckSplit = 0.8,
  minDeckRail = 96,
  maxDeckRail = 320
export const clampDeckSplit = (split) => Math.max(minDeckSplit, Math.min(maxDeckSplit, split))
export const clampDeckRail = (width) => Math.round(Math.max(minDeckRail, Math.min(maxDeckRail, width)))
// The slide to follow after a refresh: the first one that is new or whose content changed.
export function changedSlide(previous, next) {
  if (!previous.length) return -1
  const before = new Map(previous.map((slide) => [slide.path, slide.content]))
  return next.findIndex((slide) => before.get(slide.path) !== slide.content)
}
// The text box under a point: the closest element with its own text. Inline markup such as
// <b> belongs to the text around it.
export function slideText(doc, node) {
  const own = (el) => [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim())
  const top = (el) => !el || el === doc.body || el === doc.documentElement
  let el = node?.nodeType === 1 ? node : node?.parentElement
  while (!top(el) && !own(el)) el = el.parentElement
  if (top(el)) return null
  while (!top(el.parentElement) && doc.defaultView.getComputedStyle(el).display === 'inline' && own(el.parentElement))
    el = el.parentElement
  return el
}
// An element's position from the root element, as child indexes, to find it again in the source.
export function slidePath(doc, el) {
  const steps = []
  for (; el !== doc.documentElement; el = el.parentElement) steps.unshift([...el.parentElement.children].indexOf(el))
  return steps
}
// An element's own translate, in slide pixels, which is how the editor moves it.
export function slideTranslation(el) {
  const [x = 0, y = 0] = (el.style.translate || '').split(/\s+/).map((part) => parseFloat(part) || 0)
  return [x, y]
}
// Slides use system fonts only, so the toolbar offers common macOS and Linux families.
export const slideFonts = [
  ['System', 'system-ui, -apple-system, sans-serif'],
  ['Helvetica Neue', '"Helvetica Neue", Helvetica, Arial, sans-serif'],
  ['Arial', 'Arial, Helvetica, sans-serif'],
  ['Avenir Next', '"Avenir Next", Avenir, sans-serif'],
  ['Futura', 'Futura, "Century Gothic", sans-serif'],
  ['Georgia', 'Georgia, serif'],
  ['Times New Roman', '"Times New Roman", Times, serif'],
  ['Palatino', 'Palatino, "Palatino Linotype", serif'],
  ['Menlo', 'Menlo, Monaco, monospace'],
]
// The toolbar's name for a computed font-family: a known family, or the first family as written.
export function fontLabel(family = '') {
  const first = family
    .split(',')[0]
    .trim()
    .replace(/^["']|["']$/g, '')
  if (['system-ui', '-apple-system', 'BlinkMacSystemFont'].includes(first)) return 'System'
  return slideFonts.find(([label]) => label.toLowerCase() === first.toLowerCase())?.[0] || first
}
// Color inputs take #rrggbb; computed colors are rgb() or rgba().
export function hexColor(color = '') {
  const parts = color.match(/\d+(\.\d+)?/g)
  if (!parts || parts.length < 3) return '#000000'
  return (
    '#' +
    parts
      .slice(0, 3)
      .map((n) => Math.round(+n).toString(16).padStart(2, '0'))
      .join('')
  )
}
// Applies an edit to the slide's source rather than the rendered page, so the editor's markup
// never ends up in the file. It refuses when the source no longer matches what was edited.
export function applySlideEdit(source, { path, before, html, style }) {
  const doc = new DOMParser().parseFromString(source, 'text/html')
  let el = doc.documentElement
  for (const index of path) el = el?.children[index]
  if (!el || el.innerHTML !== before)
    throw Error('This text could not be found in the slide’s file. It may have changed, or a script may create it.')
  el.innerHTML = html
  if (style) el.setAttribute('style', style)
  else el.removeAttribute('style')
  const doctype = source.match(/^\s*<!doctype[^>]*>/i)?.[0].trim()
  return (doctype ? doctype + '\n' : '') + doc.documentElement.outerHTML
}
// A CSS selector the agent can find an element by in the slide's source: the closest id, then
// tags with up to two classes, numbered among siblings of the same tag.
export function slideSelector(el) {
  const doc = el.ownerDocument,
    steps = []
  for (; el && el !== doc.body && el !== doc.documentElement; el = el.parentElement) {
    if (el.id) {
      steps.unshift('#' + el.id)
      break
    }
    let step =
      el.localName +
      [...el.classList]
        .slice(0, 2)
        .map((name) => '.' + name)
        .join('')
    const same = [...el.parentElement.children].filter((sibling) => sibling.localName === el.localName)
    if (same.length > 1) step += `:nth-of-type(${same.indexOf(el) + 1})`
    steps.unshift(step)
  }
  return steps.join(' > ') || 'body'
}
// A comment on a slide's element, as one line for the agent's prompt. It names the slide's file,
// the element and the start of its text, so the agent can find what the user means.
export function slideComment({ path, selector, text = '', note }) {
  const line = (value) => value.replace(/\s+/g, ' ').trim()
  const quote = line(text)
  const excerpt = quote.length > 60 ? quote.slice(0, 59).trimEnd() + '…' : quote
  return `In the slide ${path}, element \`${selector}\`${excerpt ? ` ("${excerpt}")` : ''}: ${line(note)}`
}
