import DOMPurify from 'dompurify'
import { Marked, Renderer } from 'marked'

// Rendered HTML shares the webview with the Go bridge, and GitHub bodies and agent notes
// are untrusted, so every v-html goes through sanitize. Tests pass a DOM-backed purifier.
export function sanitize(html, purifier = DOMPurify, forbidTags = [], forbidAttributes = []) {
  return purifier.sanitize(html, {
    FORBID_TAGS: ['form', 'input', 'button', 'iframe', 'style', 'script', ...forbidTags],
    FORBID_ATTR: ['style', ...forbidAttributes],
  })
}

// Task-list checkboxes would be inputs, which sanitize removes, so they render as
// read-only marks instead.
const markdownOptions = {
  gfm: true,
  async: false,
  renderer: {
    checkbox: ({ checked }) =>
      `<span class="task-mark" role="checkbox" aria-checked="${checked}" aria-disabled="true"></span> `,
  },
}
const marked = new Marked(markdownOptions)
const chatMarked = new Marked({
  ...markdownOptions,
  renderer: {
    ...markdownOptions.renderer,
    image({ href, text }) {
      return `<a href="#" class="chat-image-load" data-image-path="${escapeMath(href)}" data-image-alt="${escapeMath(text)}">Load image${text ? `: ${escapeMath(text)}` : ''}</a>`
    },
    table(token) {
      return `<div class="chat-table-scroll" role="region" aria-label="Table" tabindex="0">${Renderer.prototype.table.call(this, token)}</div>\n`
    },
  },
})

// Chat math is converted to MathML before sanitizing. The small renderer supports the
// common notation used in agent answers without evaluating arbitrary TeX commands.
const mathTags = [
  'math',
  'semantics',
  'annotation',
  'mrow',
  'mi',
  'mn',
  'mo',
  'mtext',
  'mfrac',
  'msqrt',
  'mroot',
  'msup',
  'msub',
  'msubsup',
  'mtable',
  'mtr',
  'mtd',
]
const mathCommands = {
  alpha: 'α',
  beta: 'β',
  gamma: 'γ',
  delta: 'δ',
  epsilon: 'ϵ',
  theta: 'θ',
  lambda: 'λ',
  mu: 'μ',
  pi: 'π',
  rho: 'ρ',
  sigma: 'σ',
  phi: 'ϕ',
  omega: 'ω',
  Gamma: 'Γ',
  Delta: 'Δ',
  Theta: 'Θ',
  Lambda: 'Λ',
  Pi: 'Π',
  Sigma: 'Σ',
  Phi: 'Φ',
  Omega: 'Ω',
  times: '×',
  cdot: '·',
  pm: '±',
  le: '≤',
  leq: '≤',
  ge: '≥',
  geq: '≥',
  neq: '≠',
  infty: '∞',
  right: '→',
  left: '←',
  rightarrow: '→',
  approx: '≈',
}

function escapeMath(value) {
  return value.replace(
    /[&<>"']/g,
    (char) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char],
  )
}

function mathRow(source) {
  const nodes = []
  const push = (tag, value) => nodes.push(`<${tag}>${value}</${tag}>`)
  const readGroup = (input, start) => {
    if (input[start] !== '{') return [input[start] || '', start + 1]
    let depth = 1
    for (let i = start + 1; i < input.length; i++) {
      if (input[i] === '{') depth++
      if (input[i] === '}' && --depth === 0) return [input.slice(start + 1, i), i + 1]
    }
    return [input.slice(start + 1), input.length]
  }
  for (let i = 0; i < source.length;) {
    const char = source[i]
    if (/\s/.test(char)) {
      i++
      continue
    }
    if (char === '\\') {
      const command = source.slice(i + 1).match(/^[A-Za-z]+/)?.[0]
      if (command) {
        i += command.length + 1
        if (command === 'frac' || command === 'dfrac' || command === 'tfrac') {
          const [numerator, next] = readGroup(source, i)
          const [denominator, end] = readGroup(source, next)
          nodes.push(`<mfrac>${mathRow(numerator)}${mathRow(denominator)}</mfrac>`)
          i = end
          continue
        }
        if (command === 'sqrt') {
          const [body, end] = readGroup(source, i)
          nodes.push(`<msqrt>${mathRow(body)}</msqrt>`)
          i = end
          continue
        }
        if (command === 'text' || command === 'mathrm' || command === 'mathbf') {
          const [body, end] = readGroup(source, i)
          push(command === 'text' ? 'mtext' : 'mi', escapeMath(body))
          i = end
          continue
        }
        if (command === 'left' || command === 'right') continue
        if (command === '\\') {
          nodes.push('</mtd></mtr><mtr><mtd>')
          continue
        }
        if (mathCommands[command]) {
          push('mo', mathCommands[command])
          continue
        }
        push('mtext', escapeMath(`\\${command}`))
        continue
      }
      const escaped = source[i + 1] || ''
      push('mo', escapeMath(escaped))
      i += 2
      continue
    }
    if (char === '^' || char === '_') {
      const previous = nodes.pop() || '<mi></mi>'
      const [argument, end] = readGroup(source, i + 1)
      const tag = char === '^' ? 'msup' : 'msub'
      nodes.push(`<${tag}>${previous}${mathRow(argument)}</${tag}>`)
      i = end
      continue
    }
    if (char === '&') {
      nodes.push('</mtd><mtd>')
      i++
      continue
    }
    if (char === '{' || char === '}') {
      i++
      continue
    }
    if (/[0-9]/.test(char)) {
      const value = source.slice(i).match(/^[0-9]+(?:\.[0-9]+)?/)?.[0] || char
      push('mn', value)
      i += value.length
      continue
    }
    if (/[A-Za-z]/.test(char)) {
      const value = source.slice(i).match(/^[A-Za-z]+/)?.[0] || char
      push('mi', escapeMath(value))
      i += value.length
      continue
    }
    push('mo', escapeMath(char))
    i++
  }
  return `<mrow>${nodes.join('')}</mrow>`
}

function renderMath(source, display) {
  const matrix = source.match(/\\begin\{(v?matrix|Vmatrix|bmatrix|pmatrix|array)\}([\s\S]*?)\\end\{\1\}/)
  let body = mathRow(source)
  if (matrix) {
    const rows = matrix[2].trim().split(/\\\\\s*/)
    const table = rows
      .map(
        (row) =>
          `<mtr>${row
            .split('&')
            .map((cell) => `<mtd>${mathRow(cell)}</mtd>`)
            .join('')}</mtr>`,
      )
      .join('')
    const left =
      matrix[1] === 'vmatrix'
        ? '|'
        : matrix[1] === 'Vmatrix'
          ? '‖'
          : matrix[1] === 'bmatrix'
            ? '['
            : matrix[1] === 'pmatrix'
              ? '('
              : ''
    const right =
      matrix[1] === 'vmatrix'
        ? '|'
        : matrix[1] === 'Vmatrix'
          ? '‖'
          : matrix[1] === 'bmatrix'
            ? ']'
            : matrix[1] === 'pmatrix'
              ? ')'
              : ''
    body = `<mrow>${left ? `<mo fence="true">${left}</mo>` : ''}<mtable>${table}</mtable>${right ? `<mo fence="true">${right}</mo>` : ''}</mrow>`
  }
  return `<math xmlns="http://www.w3.org/1998/Math/MathML" display="${display ? 'block' : 'inline'}">${body}</math>`
}

// Inline math follows Pandoc: no space inside the dollars and no digit after the closing
// one, so prices and shell variables such as $5 or $HOME stay text.
const chatMathPattern = /\$\$([\s\S]+?)\$\$|\$(?![\s$])([^\n$]*?[^\s$])\$(?!\d)/g

function renderChatMath(source) {
  let output = ''
  let index = 0
  const codePattern = /(`+)[\s\S]*?\1|^ {4}[^\n]*(?:\n {4}[^\n]*)*/gm
  for (const match of source.matchAll(codePattern)) {
    const start = match.index
    const end = start + match[0].length
    const parsed = source
      .slice(index, start)
      .replace(chatMathPattern, (whole, block, inline) => renderMath(block ?? inline, block !== undefined))
    output += parsed + match[0]
    index = end
  }
  const code = source
    .slice(index)
    .replace(chatMathPattern, (whole, block, inline) => renderMath(block ?? inline, block !== undefined))
  return output + code
}

export function renderMarkdown(text, purifier = DOMPurify) {
  return sanitize(marked.parse(text || ''), purifier)
}

// Agent output can include remote media. Chat only renders text and links users can open.
export function renderChatMarkdown(text, purifier = DOMPurify) {
  const allowedMathPurifier = {
    sanitize(html, config) {
      return purifier.sanitize(html, {
        ...config,
        ADD_TAGS: [...mathTags],
        ADD_ATTR: ['xmlns', 'display'],
      })
    },
  }
  return sanitize(
    chatMarked.parse(renderChatMath(text || '')),
    allowedMathPurifier,
    ['img', 'picture', 'audio', 'video', 'source', 'svg'],
    ['ping'],
  )
}

// Renders tokens already lexed, such as one block of a document.
export function renderMarkdownTokens(tokens, purifier = DOMPurify) {
  return sanitize(marked.parser(tokens), purifier)
}
