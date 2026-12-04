import { agents } from './appearance.js'

// Snapshots and live events share a revision, so a slow snapshot cannot replace newer output.
export function applyChatUpdate(state, update) {
  if (update.revision < state.revision) return state
  const messages = [...(Array.isArray(update.messages) ? update.messages : state.messages)]
  if (update.message) {
    const index = messages.findIndex((message) => message.id === update.message.id)
    if (index < 0) messages.push(update.message)
    else messages[index] = update.message
  }
  return {
    ...state,
    ...update,
    messages: update.dropped?.length ? messages.filter((message) => !update.dropped.includes(message.id)) : messages,
  }
}
// Attached files go after the message as paths the agent reads with its own tools.
export function withAttachments(text, paths = []) {
  if (!paths.length) return text
  const list = 'Attached files:\n' + paths.map((path) => '- ' + path).join('\n')
  return text.trim() ? text + '\n\n' + list : list
}
export const fileName = (path) => path.split('/').filter(Boolean).pop() || path
export const supportsChat = (id) => agents.some((agent) => agent.id === id && agent.chat)
