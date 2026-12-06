---
name: orchestra
description: Use the Orchestra CLI to open a local dev server or generated HTML in the built-in browser, coordinate with other agent sessions, and share workspace Scratchpad notes. Use when ORCHESTRA_SESSION_ID is set and the task involves showing a page or localhost preview, another session, a review or hand-off, an inbox request, or workspace notes.
---
You are running inside an Orchestra session when ORCHESTRA_SESSION_ID is set.
Before using the CLI, run `orchestra guide` and follow it. If the command is
missing, say that Orchestra must be updated, and do not guess commands.

The browser command works with any agent that can run terminal commands:
`orchestra browser open <url-or-html-path>`. Start a dev server and wait for it
to respond before opening localhost. The command presents the page to the user;
it does not inspect or test the page.
