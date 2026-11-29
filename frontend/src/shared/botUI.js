import { h } from 'vue'
import { z } from 'zod'
import { createLibrary, defineComponent } from '@openuidev/vue-lang'

// The bot's generative UI: components a reply can draw with OpenUI Lang inside an ```openui
// fence. They render only text and links Orchestra builds itself, never model HTML, and
// follow the app's theme through the classes in style.css.

// The view sets how links open, so this module stays free of the Wails bridge for tests.
let openLink = () => {}
export function setBotLinkOpener(open) {
  openLink = open
}

const web = (url) => (/^https?:\/\//i.test(url || '') ? url : '')

function link(url, children, className) {
  const href = web(url)
  if (!href) return h('span', { class: className }, children)
  return h(
    'a',
    {
      class: className,
      href,
      onClick: (event) => {
        event.preventDefault()
        openLink(href)
      },
    },
    children,
  )
}

const NewsCard = defineComponent({
  name: 'NewsCard',
  description: 'A news story or article: headline, short summary, source, link, optional image and date.',
  props: z.object({
    title: z.string().describe('Headline'),
    summary: z.string().optional().describe('One or two sentences'),
    source: z.string().optional().describe('Publication or site name'),
    url: z.string().optional().describe('https link to the article'),
    image: z.string().optional().describe('https image URL from the article'),
    date: z.string().optional().describe('Publication date, as the user would write it'),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () => {
      const { title, summary, source, url, image, date } = p.props
      const meta = [source, date].filter(Boolean).join(' · ')
      return h('article', { class: 'bot-ui-card bot-ui-news' }, [
        web(image)
          ? h('img', {
              class: 'bot-ui-image',
              src: web(image),
              alt: '',
              loading: 'lazy',
              referrerpolicy: 'no-referrer',
              // A site may refuse images shown elsewhere; the card reads fine without one.
              onError: (event) => event.target.remove(),
            })
          : null,
        h('div', { class: 'bot-ui-card-body' }, [
          meta ? h('p', { class: 'bot-ui-meta' }, meta) : null,
          link(url, title, 'bot-ui-title'),
          summary ? h('p', { class: 'bot-ui-text' }, summary) : null,
        ]),
      ])
    },
  },
})

const Stat = defineComponent({
  name: 'Stat',
  description: 'A key number: label, value and an optional change, such as a price or score.',
  props: z.object({
    label: z.string(),
    value: z.string(),
    change: z.string().optional().describe('Such as "+2.4%"'),
    trend: z.enum(['up', 'down', 'flat']).optional(),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () =>
      h('div', { class: 'bot-ui-card bot-ui-stat' }, [
        h('p', { class: 'bot-ui-meta' }, p.props.label),
        h('strong', { class: 'bot-ui-value' }, p.props.value),
        p.props.change ? h('span', { class: ['bot-ui-change', p.props.trend] }, p.props.change) : null,
      ]),
  },
})

const Table = defineComponent({
  name: 'Table',
  description: 'Rows of data with column headings, for comparisons and lists of facts.',
  props: z.object({
    columns: z.array(z.string()),
    rows: z.array(z.array(z.string())),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () =>
      h('div', { class: 'bot-ui-table' }, [
        h('table', [
          h(
            'thead',
            h(
              'tr',
              (p.props.columns || []).map((c) => h('th', c)),
            ),
          ),
          h(
            'tbody',
            (p.props.rows || []).map((row) =>
              h(
                'tr',
                (row || []).map((c) => h('td', c)),
              ),
            ),
          ),
        ]),
      ]),
  },
})

const Callout = defineComponent({
  name: 'Callout',
  description: 'A short highlighted note, warning or result.',
  props: z.object({
    text: z.string(),
    tone: z.enum(['info', 'success', 'warning', 'error']).optional(),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () => h('p', { class: ['bot-ui-callout', p.props.tone || 'info'] }, p.props.text),
  },
})

const Text = defineComponent({
  name: 'Text',
  description: 'A plain paragraph between other components.',
  props: z.object({ text: z.string() }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () => h('p', { class: 'bot-ui-text' }, p.props.text),
  },
})

const Child = z.union([NewsCard.ref, Stat.ref, Table.ref, Callout.ref, Text.ref])

const Stack = defineComponent({
  name: 'Stack',
  description: 'The root. Lays out components as a vertical list, or as a grid of cards.',
  props: z.object({
    children: z.array(Child),
    layout: z.enum(['list', 'grid']).optional().describe('"grid" for several cards or stats'),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () =>
      h(
        'div',
        { class: ['bot-ui-stack', p.props.layout === 'grid' ? 'grid' : 'list'] },
        p.renderNode(p.props.children),
      ),
  },
})

export const botLibrary = createLibrary({ components: [Stack, NewsCard, Stat, Table, Callout, Text], root: 'Stack' })

// botUIPrompt is appended to the bot's system prompt; internal/core/bot_ui_prompt.txt keeps a
// copy for the Go side, and a test checks the two match.
export function botUIPrompt() {
  return [
    '# Rich replies',
    '',
    'Reply in Markdown. Orchestra also draws components: whenever a reply lists news stories or articles, key numbers or a comparison, show them with an OpenUI Lang program inside a fenced code block whose language is `openui`, not as a Markdown list. For news, use one NewsCard per story with its link and image: when you fetch a feed or page, also extract the image URL of each story (RSS media:content, enclosure or the <img> in its description, or the og:image of the article) instead of cutting it off. The rest of the reply stays Markdown. Use at most one block per reply, keep prose outside it, and only use https links and images you actually found.',
    '',
    '```openui',
    'root = Stack([story1, story2], "grid")',
    'story1 = NewsCard("Headline", "One-sentence summary.", "Source", "https://example.com/story", "https://example.com/story.jpg", "Nov 29")',
    'story2 = NewsCard("Another headline", "Summary.", "Source", "https://example.com/other")',
    '```',
    '',
    botLibrary.prompt({ preamble: '' }).trim(),
  ].join('\n')
}

// splitReply separates a reply into Markdown and OpenUI parts, keeping their order. An open
// fence at the end is still streaming and renders as it arrives.
export function splitReply(text) {
  const parts = []
  const fence = /^```openui[^\n]*\n([\s\S]*?)(?:^```[ \t]*$|$(?![\s\S]))/gm
  let last = 0
  for (const match of text.matchAll(fence)) {
    if (match.index > last) parts.push({ kind: 'markdown', text: text.slice(last, match.index) })
    parts.push({ kind: 'openui', text: match[1], open: !/```[ \t]*$/.test(match[0]) })
    last = match.index + match[0].length
  }
  if (last < text.length) parts.push({ kind: 'markdown', text: text.slice(last) })
  return parts.filter((p) => p.kind === 'openui' || p.text.trim())
}
