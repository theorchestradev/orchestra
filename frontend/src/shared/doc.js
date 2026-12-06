import DOMPurify from 'dompurify'
import { Lexer } from 'marked'
import { renderMarkdownTokens, sanitize } from './markdown.js'
import { renderCodeBlock } from './syntax.js'

// The terminal's share of a doc session's width, in the same range Settings keeps.
export const minDocSplit = 0.2,
  maxDocSplit = 0.8
export const clampDocSplit = (split) => Math.max(minDocSplit, Math.min(maxDocSplit, split))

// A document is shown as its top-level Markdown blocks. Each keeps its source, so saving an
// edit rewrites only the blocks the user changed and the agent's Markdown stays as written.
// Link definitions render nothing, so they are kept apart and saved at the end.
export function docBlocks(source, purifier = DOMPurify) {
  const tokens = new Lexer({ gfm: true }).lex(source || '')
  const blocks = tokens
    .filter((token) => token.type !== 'space' && token.type !== 'def')
    .map((token) => ({
      raw: token.raw.replace(/\n+$/, ''),
      html:
        token.type === 'code' && !token.codeBlockStyle
          ? codeBlock(token, purifier)
          : renderMarkdownTokens(Object.assign([token], { links: tokens.links }), purifier),
      heading: token.type === 'heading' ? { depth: token.depth, text: token.text } : null,
    }))
  blocks.definitions = tokens.filter((token) => token.type === 'def').map((token) => token.raw.replace(/\n+$/, ''))
  return blocks
}

// Fenced code is highlighted with the theme's syntax colors. The language stays on the element so
// an edited block keeps its fence.
function codeBlock(token, purifier) {
  const language = /^[\w+#.-]+$/.test(token.lang || '') ? token.lang : ''
  return sanitize(
    `<pre><code class="hljs${language ? ' language-' + language : ''}">${renderCodeBlock(token.text, language, purifier)}</code></pre>`,
    purifier,
  )
}

// The first block whose source differs, so the view can follow the agent as it writes.
export function changedBlock(previous, next) {
  if (!previous.length) return -1
  return next.findIndex((block, i) => previous[i]?.raw !== block.raw)
}

// The blocks of next that differ from previous, as [start, end), so the view can show what the
// agent wrote; null when nothing was added or changed.
export function changedRange(previous, next) {
  const start = changedBlock(previous, next)
  if (start < 0) return null
  let p = previous.length,
    n = next.length
  while (n > start && p > start && previous[p - 1].raw === next[n - 1].raw) (p--, n--)
  return n > start ? { start, end: n } : null
}

// The Markdown for the editor's content. original maps each untouched block element to the
// HTML it was rendered with and its source; every other block is converted from the page.
export function docMarkdown(root, original, definitions = []) {
  const parts = []
  for (const node of root.childNodes) {
    const block = original.get(node)
    if (block && node.innerHTML === block.html) parts.push(block.raw)
    else parts.push(...blockMarkdown(node))
  }
  if (definitions.length) parts.push(definitions.join('\n'))
  const text = parts.filter((part) => part.trim()).join('\n\n')
  return text ? text + '\n' : ''
}

const blockTags = new Set([
  'P',
  'DIV',
  'H1',
  'H2',
  'H3',
  'H4',
  'H5',
  'H6',
  'UL',
  'OL',
  'BLOCKQUOTE',
  'PRE',
  'HR',
  'TABLE',
])

// Block Markdown for a node, as a list of blocks to join with blank lines.
function blockMarkdown(node) {
  if (node.nodeType === 3) return [paragraph(node.textContent)]
  if (node.nodeType !== 1) return []
  const tag = node.tagName
  if (/^H[1-6]$/.test(tag)) return ['#'.repeat(+tag[1]) + ' ' + inline(node).trim()]
  if (tag === 'UL' || tag === 'OL') return [list(node)]
  if (tag === 'BLOCKQUOTE') return [container(node).join('\n\n').replace(/^/gm, '> ').replace(/^> $/gm, '>')]
  if (tag === 'HR') return ['---']
  if (tag === 'TABLE') return [table(node)]
  if (tag === 'PRE') {
    const code = node.textContent.replace(/\n$/, ''),
      language = node.querySelector('code')?.className.match(/language-(\S+)/)?.[1] || ''
    const fence = '`'.repeat(Math.max(3, ...[...code.matchAll(/`+/g)].map((m) => m[0].length + 1)))
    return [fence + language + '\n' + code + '\n' + fence]
  }
  return container(node)
}

// A paragraph, or a container such as the editor's block wrappers and the divs WebKit creates on
// Return: inline runs become paragraphs and nested blocks keep their own form.
function container(node) {
  const parts = []
  let run = []
  const flush = () => {
    if (run.length) parts.push(paragraph(run.map(inline).join('')))
    run = []
  }
  for (const child of node.childNodes) {
    if (child.nodeType === 1 && blockTags.has(child.tagName)) {
      flush()
      parts.push(...blockMarkdown(child))
    } else run.push(child)
  }
  flush()
  return parts.filter((part) => part.trim())
}

// A line break the user entered, kept apart from the source's soft breaks until the paragraph
// knows whether it is the trailing break WebKit leaves in an empty line.
const lineBreak = '\u0000'

// Text that would start a heading, quote or list is escaped so it stays a paragraph.
function paragraph(text) {
  return text
    .split('\n')
    .map((line) => line.trim())
    .join('\n')
    .trim()
    .replace(/\u0000+$/, '')
    .replace(/\u0000\n?/g, '\\\n')
    .replace(/^(#{1,6}\s|>|[-+*]\s|\d+[.)]\s)/, '\\$1')
}

function list(node) {
  let n = +(node.getAttribute('start') || 1)
  return [...node.children]
    .filter((item) => item.tagName === 'LI')
    .map((item) => {
      const number = node.tagName === 'OL' ? `${n++}. ` : '- ',
        task = item.querySelector(':scope > .task-mark, :scope > p > .task-mark')
      const text = [],
        nested = []
      for (const child of item.childNodes) {
        if (child.nodeType === 1 && (child.tagName === 'UL' || child.tagName === 'OL')) nested.push(list(child))
        else text.push(inline(child))
      }
      const line =
        number +
        (task ? (task.getAttribute('aria-checked') === 'true' ? '[x] ' : '[ ] ') : '') +
        text.join(' ').replaceAll(lineBreak, ' ').replace(/\s+/g, ' ').trim()
      // Nested lists line up under the item's text.
      return [line, ...nested.map((sub) => sub.replace(/^/gm, ' '.repeat(number.length)))].join('\n')
    })
    .join('\n')
}

function table(node) {
  const rows = [...node.querySelectorAll('tr')].map((row) =>
    [...row.children].map((cell) => inline(cell).trim().replace(/\|/g, '\\|')),
  )
  if (!rows.length) return ''
  const line = (cells) => '| ' + cells.join(' | ') + ' |'
  return [line(rows[0]), line(rows[0].map(() => '---')), ...rows.slice(1).map(line)].join('\n')
}

// Inline Markdown for a node's content.
function inline(node) {
  if (node.nodeType === 3) return escape(node.textContent)
  if (node.nodeType !== 1) return ''
  const content = () => [...node.childNodes].map(inline).join('')
  const wrap = (mark) => {
    const text = content()
    // Markdown emphasis cannot start or end with a space, so spaces move outside the marks.
    const [, before, inner, after] = text.match(/^(\s*)([\s\S]*?)(\s*)$/)
    return inner ? before + mark + inner + mark + after : text
  }
  switch (node.tagName) {
    case 'STRONG':
    case 'B':
      return wrap('**')
    case 'EM':
    case 'I':
      return wrap('*')
    case 'DEL':
    case 'S':
    case 'STRIKE':
      return wrap('~~')
    case 'CODE': {
      const text = node.textContent,
        ticks = '`'.repeat(Math.max(1, ...[...text.matchAll(/`+/g)].map((m) => m[0].length + 1)))
      return text ? ticks + (text.startsWith('`') ? ' ' + text + ' ' : text) + ticks : ''
    }
    case 'A':
      return '[' + content() + '](' + (node.getAttribute('href') || '') + ')'
    case 'IMG':
      return '![' + escape(node.getAttribute('alt') || '') + '](' + (node.getAttribute('src') || '') + ')'
    case 'BR':
      return lineBreak
    case 'SPAN':
      return node.classList.contains('task-mark') ? '' : content()
    default:
      return content()
  }
}

// Typed characters that Markdown would read as markup stay literal.
const escape = (text) => text.replace(/[\u00a0\u0000]/g, ' ').replace(/([\\`*_[\]<])/g, '\\$1')

// A standalone page for printing the document to PDF: light paper whatever the app's theme, and
// headings, code and quotes kept together across page breaks.
export function docPrintHTML(title, blocks) {
  const escaped = String(title).replace(
    /[&<>"]/g,
    (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c],
  )
  return `<!doctype html><html><head><meta charset="utf-8"><title>${escaped}</title><style>
body { margin: 0; color: #1d1d1f; background: white; font: 11pt/1.55 -apple-system, BlinkMacSystemFont, "Helvetica Neue", sans-serif; }
h1, h2, h3, h4, h5, h6 { line-height: 1.25; margin: 1.4em 0 0.5em; break-after: avoid; }
h1 { font-size: 22pt; margin-top: 0; } h2 { font-size: 16pt; } h3 { font-size: 13pt; }
p, ul, ol, blockquote, pre, table { margin: 0 0 0.8em; }
pre, blockquote, table, img, li { break-inside: avoid; }
code { font: 9.5pt ui-monospace, Menlo, monospace; background: #f2f2f4; border-radius: 3px; padding: 0.1em 0.3em; }
pre { background: #f2f2f4; border-radius: 6px; padding: 10px 12px; white-space: pre-wrap; }
pre code { background: none; padding: 0; }
blockquote { border-left: 3px solid #c7c7cc; padding-left: 12px; color: #48484a; }
table { border-collapse: collapse; } th, td { border: 1px solid #d1d1d6; padding: 4px 8px; text-align: left; }
img { max-width: 100%; } a { color: #0a5bd6; } hr { border: 0; border-top: 1px solid #d1d1d6; }
.task-mark::before { content: '☐ '; } .task-mark[aria-checked='true']::before { content: '☑ '; }
</style></head><body>${blocks.map((block) => block.html).join('\n')}</body></html>`
}
