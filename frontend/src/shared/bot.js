// Messages within half an hour of each other share one timestamp, like a chat thread.
export const botGroupGap = 30 * 60 * 1000

export function botGroups(messages, gap = botGroupGap) {
  const groups = []
  for (const message of messages) {
    const last = groups.at(-1)
    if (last && message.createdAt - last.end < gap) {
      last.messages.push(message)
      last.end = message.createdAt
    } else groups.push({ id: message.id, at: message.createdAt, end: message.createdAt, messages: [message] })
  }
  return groups
}

export function botStatus(bot) {
  if (!bot) return ''
  if (bot.paused) return 'Paused'
  if (!bot.replying) return 'Ready'
  const reply = bot.messages?.find((m) => m.id === bot.replying)
  if (reply?.steps?.some((step) => step.approval)) return 'Waiting for your approval…'
  return bot.messages?.find((m) => m.id === bot.replying)?.routine ? 'Working on a scheduled task…' : 'Replying…'
}

const computerLabels = {
  off: 'Off',
  preparing: 'Preparing…',
  starting: 'Starting…',
  running: 'Running',
  error: 'Error',
}

export function computerLabel(computer) {
  return computerLabels[computer?.status] || 'Off'
}

export function stepStatus(step) {
  if (step.approval) return 'Waiting for you'
  if (step.running) return 'Running…'
  if (step.error === 'Denied by you.') return 'Denied'
  if (step.error?.startsWith('Not allowed')) return 'Not allowed'
  if (step.error) return 'Failed'
  if (step.output === 'Allowed by you.') return 'Allowed'
  return step.exit ? `Exit ${step.exit}` : ''
}

// Keys the screen view forwards by their X keysym names. Tab is left out so keyboard focus
// can always leave the screen.
const keySyms = {
  Enter: 'Return',
  Backspace: 'BackSpace',
  Escape: 'Escape',
  Delete: 'Delete',
  Insert: 'Insert',
  Home: 'Home',
  End: 'End',
  PageUp: 'Prior',
  PageDown: 'Next',
  ArrowLeft: 'Left',
  ArrowRight: 'Right',
  ArrowUp: 'Up',
  ArrowDown: 'Down',
}

// screenKey turns a keydown on the screen view into desktop input, or null to let the app
// handle it. Command acts as Control, as Linux apps expect.
export function screenKey(event) {
  if (event.isComposing || event.key === 'Tab') return null
  const modifiers = []
  if (event.ctrlKey || event.metaKey) modifiers.push('ctrl')
  if (event.altKey) modifiers.push('alt')
  const named = keySyms[event.key] || (/^F([1-9]|1[0-2])$/.test(event.key) ? event.key : '')
  if (named) {
    if (event.shiftKey) modifiers.push('shift')
    return { name: 'press_keys', input: { keys: [...modifiers, named].join('+') } }
  }
  if ([...event.key].length !== 1) return null
  if (!modifiers.length) return { name: 'type_text', input: { text: event.key } }
  if (!/^[a-z0-9]$/i.test(event.key)) return null
  if (event.shiftKey) modifiers.push('shift')
  return { name: 'press_keys', input: { keys: [...modifiers, event.key.toLowerCase()].join('+') } }
}

// screenPoint maps a pointer position on the scaled image to desktop pixels.
export function screenPoint(event, image) {
  const scale = image.naturalWidth / image.clientWidth || 1
  return {
    x: Math.max(0, Math.round(event.offsetX * scale)),
    y: Math.max(0, Math.round(event.offsetY * scale)),
  }
}

// Colors offered for the bot in Settings; "" follows the theme's accent.
export const botColors = ['#3b82f6', '#8b5cf6', '#ec4899', '#ef4444', '#f97316', '#eab308', '#22c55e', '#14b8a6']

export const botMascots = [
  { id: 'classic', name: 'None' },
  { id: 'octopus', name: 'Octopus', image: '/mascots/octopus.webp' },
  { id: 'fox', name: 'Fox', image: '/mascots/fox.webp' },
  { id: 'marble', name: 'Marble', image: '/mascots/marble.webp' },
  { id: 'astronaut', name: 'Astronaut', image: '/mascots/astronaut.webp' },
  { id: 'origami', name: 'Origami', image: '/mascots/origami.webp' },
  { id: 'black-cat', name: 'Black Cat', image: '/mascots/black-cat.webp' },
  { id: 'blob', name: 'Blob', image: '/mascots/blob.webp' },
  { id: 'terminal', name: 'Terminal', image: '/mascots/terminal.webp' },
  { id: 'wizard', name: 'Wizard', image: '/mascots/wizard.webp' },
  { id: 'block-bot', name: 'Block Bot', image: '/mascots/block-bot.webp' },
]

export function botMascot(id) {
  return botMascots.find((mascot) => mascot.id === id) || botMascots[0]
}

// botColorStyle sets --bot-color and a readable --on-bot-color for a #rrggbb color.
export function botColorStyle(color) {
  if (!/^#[0-9a-f]{6}$/i.test(color || '')) return {}
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(color.slice(i, i + 2), 16) / 255
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b
  return { '--bot-color': color, '--on-bot-color': luminance > 0.4 ? '#111111' : '#ffffff' }
}

// A scheduled task's reply shows once it has something to say: it stays hidden while it
// works, and one that answers the silent marker disappears when it finishes.
export const botSilent = '[silent]'
export function botMessageVisible(m, replying, debug = false) {
  if (m.error || m.steps?.some((step) => step.approval)) return true
  if (!m.routine) return m.role !== 'assistant' || Boolean(m.text) || m.id === replying || (debug && !!m.steps?.length)
  const text = m.text.trim()
  return text !== '' && !(m.id === replying && botSilent.startsWith(text)) && text !== botSilent
}

function every(n) {
  if (n % 1440 === 0) return n === 1440 ? 'Daily' : `Every ${n / 1440} days`
  if (n % 60 === 0) return n === 60 ? 'Hourly' : `Every ${n / 60} h`
  return `Every ${n} min`
}

export function routineSchedule(r, now = Date.now()) {
  const next = new Date(r.next)
  const day =
    next.toDateString() === new Date(now).toDateString()
      ? ''
      : next.toLocaleDateString([], { weekday: 'short', month: 'short', day: 'numeric' }) + ', '
  const at = day + next.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })
  if (r.paused) return r.every ? `${every(r.every)} · Off` : 'Once · Off'
  return r.every ? `${every(r.every)} · next ${at}` : `Once · ${at}`
}

// How far a scheduled task is toward its next run, from 0 to 1. A one-time task counts down
// its last hour.
export function routineProgress(r, now = Date.now()) {
  if (r.paused) return 0
  const span = (r.every || 60) * 60_000
  return Math.min(1, Math.max(0, 1 - (r.next - now) / span))
}

// A journal day, given as YYYY-MM-DD in local time, as the panel names it.
export function journalDayLabel(day, now = Date.now()) {
  const [y, m, d] = day.split('-').map(Number)
  const date = new Date(y, m - 1, d)
  const today = new Date(now)
  today.setHours(0, 0, 0, 0)
  const days = Math.round((today - date) / 86_400_000)
  if (days === 0) return 'Today'
  if (days === 1) return 'Yesterday'
  return date.toLocaleDateString([], {
    weekday: 'short',
    month: 'short',
    day: 'numeric',
    year: date.getFullYear() === today.getFullYear() ? undefined : 'numeric',
  })
}

// The routine dialog edits an interval in minutes as a count of minutes, hours or days.
export const repeatUnits = [
  [1, 'minutes'],
  [60, 'hours'],
  [1440, 'days'],
]
export function routineRepeat(every) {
  if (!every) return { once: true, count: 1, unit: 1440 }
  const unit = every % 1440 === 0 ? 1440 : every % 60 === 0 ? 60 : 1
  return { once: false, count: every / unit, unit }
}
