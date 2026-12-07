import { createApp } from 'vue'
import App from './App.vue'
import './shared/style.css'
// WebKit drags of images and links carry non-file URLs, which crash the Wails file-drop
// handler when released over the window. Selected text still drags as a Text node.
addEventListener('dragstart', (event) => event.target instanceof Element && event.preventDefault())
// Inputs default to no autocomplete, autocapitalize, autocorrect or spellcheck; a field opts back in by setting the attribute.
const plain = (root) =>
  root.querySelectorAll?.('input:not([type=checkbox]):not([type=radio]), textarea').forEach((el) => {
    for (const [name, value] of [
      ['autocomplete', 'off'],
      ['autocapitalize', 'off'],
      ['autocorrect', 'off'],
      ['spellcheck', 'false'],
    ])
      if (!el.hasAttribute(name)) el.setAttribute(name, value)
  })
new MutationObserver((records) =>
  records.forEach((r) =>
    r.addedNodes.forEach((n) => n.nodeType === 1 && (plain(n), n.matches?.('input, textarea') && plain(n.parentNode))),
  ),
).observe(document, { childList: true, subtree: true })
createApp(App).mount('#app')
