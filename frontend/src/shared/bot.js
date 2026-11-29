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
