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
  return bot.replying ? 'Replying…' : 'Ready'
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
  if (step.running) return 'Running…'
  if (step.error) return 'Failed'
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
