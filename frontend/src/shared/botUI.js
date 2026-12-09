import { computed, h, onBeforeUnmount } from 'vue'
import { z } from 'zod'
import {
  createFormValidation,
  createLibrary,
  defineComponent,
  parseStructuredRules,
  provideFormName,
  provideFormValidation,
  tagSchemaId,
  useFormName,
  useFormValidation,
  useGetFieldValue,
  useIsStreaming,
  useSetFieldValue,
  useTriggerAction,
} from '@openuidev/vue-lang'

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

// Buttons and forms. A click becomes an ActionEvent that the view turns into the user's next
// message or a link it opens; nothing runs without that click.
const action = z.any()
tagSchemaId(action, 'ActionExpression')

const Button = defineComponent({
  name: 'Button',
  description: "A button. Without an action, clicking it sends its label to you as the user's message.",
  props: z.object({
    label: z.string(),
    action: action.optional(),
    variant: z.enum(['primary', 'secondary']).optional(),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      const trigger = useTriggerAction()
      const streaming = useIsStreaming()
      const form = useFormName()
      const validation = useFormValidation()
      return () =>
        h(
          'button',
          {
            type: 'button',
            class: ['bot-ui-button', p.props.variant || (form?.value ? 'primary' : 'secondary')],
            disabled: streaming.value,
            onClick() {
              if (form?.value && validation && !validation.validateForm()) return
              trigger(p.props.label, form?.value, p.props.action)
            },
          },
          p.props.label,
        )
    },
  },
})

const Buttons = defineComponent({
  name: 'Buttons',
  description: 'A row of buttons, such as quick replies or next steps.',
  props: z.object({ buttons: z.array(Button.ref) }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () => h('div', { class: 'bot-ui-buttons' }, p.renderNode(p.props.buttons)),
  },
})

// useField keeps a form field's value in OpenUI's form state and registers its rules.
function useField(type, p) {
  const form = useFormName()
  const get = useGetFieldValue()
  const set = useSetFieldValue()
  const validation = useFormValidation()
  const name = () => p.props.name
  const rules = computed(() => parseStructuredRules(p.props.rules))
  validation?.registerField(name(), rules.value, () => get(form?.value, name()))
  onBeforeUnmount(() => validation?.unregisterField(name()))
  return {
    value: () => get(form?.value, name()),
    error: () => validation?.errors[name()],
    update(value, save) {
      set(form?.value, type, name(), value, save)
      validation?.clearFieldError(name())
    },
    check: () => validation?.validateField(name(), get(form?.value, name()), rules.value),
  }
}

const rules = z
  .object({
    required: z.boolean().optional(),
    email: z.boolean().optional(),
    minLength: z.number().optional(),
    maxLength: z.number().optional(),
    min: z.number().optional(),
    max: z.number().optional(),
  })
  .optional()
  .describe('Validation, such as {required: true}')

function fieldError(error) {
  return error ? h('span', { class: 'bot-ui-field-error', role: 'alert' }, error) : null
}

const Input = defineComponent({
  name: 'Input',
  description: 'A one-line text field.',
  props: z.object({
    name: z.string(),
    placeholder: z.string().optional(),
    type: z.enum(['text', 'email', 'number', 'date', 'time', 'url']).optional(),
    rules,
  }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      const field = useField('Input', p)
      return () => [
        h('input', {
          class: 'bot-ui-input',
          name: p.props.name,
          type: p.props.type || 'text',
          placeholder: p.props.placeholder,
          value: field.value() ?? '',
          'aria-invalid': field.error() ? 'true' : undefined,
          onInput: (event) => field.update(event.target.value, false),
          onBlur: (event) => {
            field.update(event.target.value, true)
            field.check()
          },
        }),
        fieldError(field.error()),
      ]
    },
  },
})

const TextArea = defineComponent({
  name: 'TextArea',
  description: 'A multi-line text field.',
  props: z.object({ name: z.string(), placeholder: z.string().optional(), rules }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      const field = useField('TextArea', p)
      return () => [
        h('textarea', {
          class: 'bot-ui-input',
          name: p.props.name,
          rows: 3,
          placeholder: p.props.placeholder,
          value: field.value() ?? '',
          'aria-invalid': field.error() ? 'true' : undefined,
          onInput: (event) => field.update(event.target.value, false),
          onBlur: (event) => {
            field.update(event.target.value, true)
            field.check()
          },
        }),
        fieldError(field.error()),
      ]
    },
  },
})

const SelectItem = defineComponent({
  name: 'SelectItem',
  description: 'An option of a Select.',
  props: z.object({ value: z.string(), label: z.string() }),
  component: { props: ['props', 'renderNode'], setup: () => () => null },
})

const Select = defineComponent({
  name: 'Select',
  description: 'A dropdown to pick one option.',
  props: z.object({
    name: z.string(),
    items: z.array(SelectItem.ref),
    placeholder: z.string().optional(),
    rules,
  }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      const field = useField('Select', p)
      return () => [
        h(
          'select',
          {
            class: 'bot-ui-input',
            name: p.props.name,
            value: field.value() ?? '',
            'aria-invalid': field.error() ? 'true' : undefined,
            onChange: (event) => {
              field.update(event.target.value, true)
              field.check()
            },
          },
          [
            h('option', { value: '', disabled: true }, p.props.placeholder || 'Choose…'),
            ...(p.props.items || [])
              .map((item) => item?.props)
              .filter(Boolean)
              .map((item) => h('option', { value: item.value }, item.label)),
          ],
        ),
        fieldError(field.error()),
      ]
    },
  },
})

const Checkbox = defineComponent({
  name: 'Checkbox',
  description: 'A yes or no choice.',
  props: z.object({ name: z.string(), label: z.string(), rules }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      const field = useField('Checkbox', p)
      return () =>
        h('label', { class: 'bot-ui-checkbox' }, [
          h('input', {
            type: 'checkbox',
            name: p.props.name,
            checked: !!field.value(),
            onChange: (event) => field.update(event.target.checked, true),
          }),
          p.props.label,
        ])
    },
  },
})

const FormControl = defineComponent({
  name: 'FormControl',
  description: 'A labeled form field.',
  props: z.object({ label: z.string(), field: z.union([Input.ref, TextArea.ref, Select.ref, Checkbox.ref]) }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () =>
      h('label', { class: 'bot-ui-field' }, [
        h('span', { class: 'bot-ui-meta' }, p.props.label),
        p.renderNode(p.props.field),
      ]),
  },
})

const Form = defineComponent({
  name: 'Form',
  description: "Asks the user for several answers. The submit Button sends its label and the fields' values to you.",
  props: z.object({
    name: z.string(),
    submit: Button.ref,
    fields: z.array(FormControl.ref),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup(p) {
      provideFormName(computed(() => p.props.name))
      provideFormValidation(createFormValidation())
      return () =>
        h('form', { class: 'bot-ui-card bot-ui-form', onSubmit: (event) => event.preventDefault() }, [
          p.renderNode(p.props.fields),
          h('div', { class: 'bot-ui-buttons' }, p.renderNode(p.props.submit)),
        ])
    },
  },
})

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
    actions: z.array(Button.ref).optional().describe('Next steps for this story'),
  }),
  component: {
    props: ['props', 'renderNode'],
    setup: (p) => () => {
      const { title, summary, source, url, image, date, actions } = p.props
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
          actions?.length ? h('div', { class: 'bot-ui-buttons' }, p.renderNode(actions)) : null,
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
      h('div', { class: 'markdown chat-table-scroll', role: 'region', 'aria-label': 'Table', tabindex: 0 }, [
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

const Child = z.union([NewsCard.ref, Stat.ref, Table.ref, Callout.ref, Text.ref, Buttons.ref, Form.ref])

const Stack = defineComponent({
  name: 'Stack',
  description: 'The root. Lays out components as a vertical list, or as a grid of cards.',
  props: z.object({
    children: z.array(Child),
    layout: z.enum(['list', 'grid']).optional().describe('"grid" for several cards or stats'),
  }),
  component: {
    props: ['props', 'renderNode'],
    // Buttons look up the form they are in; outside a Form there is none.
    setup(p) {
      provideFormName(computed(() => undefined))
      return () =>
        h(
          'div',
          { class: ['bot-ui-stack', p.props.layout === 'grid' ? 'grid' : 'list'] },
          p.renderNode(p.props.children),
        )
    },
  },
})

export const botLibrary = createLibrary({
  components: [
    Stack,
    NewsCard,
    Stat,
    Table,
    Callout,
    Text,
    Buttons,
    Button,
    Form,
    FormControl,
    Input,
    TextArea,
    Select,
    SelectItem,
    Checkbox,
  ],
  root: 'Stack',
})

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
    'Buttons and forms make a reply interactive. A click sends a message from the user, so offer one only for a step the user may want next:',
    '- Next steps on a card: NewsCard(..., [Button("Summarize", Action([@ToAssistant("Summarize the story: Headline")]))]).',
    '- Quick replies: Buttons([Button("Yes"), Button("No")]); a Button without an Action sends its label.',
    '- A Form when you need several answers at once, instead of asking one question at a time. Its submit Button sends its label and every field value.',
    '',
    '```openui',
    'root = Stack([trip])',
    'trip = Form("trip", Button("Plan My Trip"), [city, days, pace])',
    'city = FormControl("City", Input("city", "Lisbon", "text", {required: true}))',
    'days = FormControl("Days", Input("days", "3", "number", {required: true, min: 1}))',
    'pace = FormControl("Pace", Select("pace", [SelectItem("relaxed", "Relaxed"), SelectItem("packed", "Packed")]))',
    '```',
    '',
    botLibrary.prompt({ preamble: '' }).trim(),
  ].join('\n')
}

// actionMessage is the user message a button sends: its label or @ToAssistant text, then the
// values of the form it submits. It is "" for actions that send nothing.
export function actionMessage(event) {
  if (event?.type !== 'continue_conversation') return ''
  const lines = [String(event.humanFriendlyMessage || '').trim()]
  if (event.params?.context) lines.push(String(event.params.context))
  const fields = event.formName ? event.formState?.[event.formName] : null
  if (fields && typeof fields === 'object') {
    const values = Object.entries(fields)
      .map(([name, field]) => {
        const value = field && typeof field === 'object' && 'value' in field ? field.value : field
        if (value === undefined || value === null || value === '') return ''
        return `- ${name}: ${value === true ? 'yes' : value === false ? 'no' : value}`
      })
      .filter(Boolean)
    if (values.length) lines.push(values.join('\n'))
  }
  return lines.filter(Boolean).join('\n\n')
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
