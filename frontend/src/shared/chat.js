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
// Pasted screenshots arrive as image files; anything else in the clipboard pastes as usual.
export const pastedImages = (clipboard) =>
  Array.from(clipboard?.files || []).filter((file) => file.type.startsWith('image/'))
export const maxPastedImage = 20 * 1024 * 1024
// The bridge carries strings, so images cross it as base64.
export async function base64(blob) {
  const bytes = new Uint8Array(await blob.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(binary)
}
export const fileName = (path) => path.split('/').filter(Boolean).pop() || path
export const isImagePath = (path) => /\.(png|jpe?g|gif|webp)$/i.test(path || '')
// A sent message shows its attached files apart from its text, as the composer did.
export function splitAttachments(text = '') {
  const match = /(?:^|\n\n)Attached files:\n((?:- [^\n]+(?:\n|$))+)$/.exec(text)
  if (!match) return { text, paths: [] }
  const paths = match[1]
    .split('\n')
    .filter(Boolean)
    .map((line) => line.slice(2))
  return { text: text.slice(0, match.index), paths }
}
export const supportsChat = (id) => agents.some((agent) => agent.id === id && agent.chat)
