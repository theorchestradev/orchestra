import { countLabel, usageLevel } from './usage.js'

// Agents whose extension reports how much of the model's context window a conversation
// uses. Others have no documented source yet, so the status bar shows nothing for them.
export const contextAgents = ['pi']

function percentLabel(percent) {
  if (percent === 0) return '0%'
  if (percent < 1) return '<1%'
  return Math.round(percent) + '%'
}
function agoLabel(observedAt, now) {
  const minutes = Math.floor((now - observedAt) / 60000)
  if (minutes < 1) return 'Updated just now'
  if (minutes < 60) return `Updated ${minutes} min ago`
  const hours = Math.floor(minutes / 60)
  return hours < 24 ? `Updated ${hours} h ago` : `Updated ${Math.floor(hours / 24)} d ago`
}

// The Context status item of a running session, or null when the agent cannot report one.
// An unknown reading is never shown as zero, and a reading over the window keeps its value.
export function contextStatus(session, now = Date.now()) {
  if (!session?.running || session.restored || !contextAgents.includes(session.agent)) return null
  const c = session.context
  if (!c || c.tokens == null || !(c.window > 0)) {
    const detail = c?.window ? 'Available after the next response' : 'No reading yet'
    return { value: '–', level: '', label: 'Context unavailable', title: `Context unavailable · ${detail}` }
  }
  const percent = (c.tokens / c.window) * 100
  const value = percentLabel(percent)
  const tokens = `About ${countLabel(c.tokens)} of ${countLabel(c.window)} tokens (estimated)`
  return {
    value,
    level: percent > 100 ? 'critical' : usageLevel(percent),
    label: `Context ${value} used. ${tokens}.`,
    title: [`Context ${value} used`, tokens, c.model, c.observedAt && agoLabel(c.observedAt, now)]
      .filter(Boolean)
      .join(' · '),
  }
}
