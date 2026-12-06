# Chat and CLI

Orchestra opens agent sessions in CLI by default, including sessions saved before
Chat was added. In **Settings → Chat Interface**, choose a default for new
Claude Code, Pi, Codex, and Antigravity CLI sessions. **New Session → Interface** can override that
default. Agents without a Chat adapter continue to use CLI.

To change an existing session, finish or interrupt the turn, click **Stop
Session**, pick the interface, and click **Resume Session**. Orchestra uses the
same repository, worktree, account profile, model, effort, and conversation ID.
A missing ID or missing provider transcript prevents resuming. **Start New
Conversation** explicitly starts a separate conversation. Earlier CLI messages
remain in the provider's conversation and are not imported into the Chat display.

## Using Chat

Enter sends a message. Shift+Enter adds a newline. Expand a tool row to read its
arguments and text result. **Allow Once** and **Deny** apply to the individual
request shown. **Interrupt** asks the agent to stop the current turn while keeping
the process available for the next message.

Claude Code uses bidirectional JSON over stdio with its default permission mode.
Orchestra forwards approval requests the CLI emits and declines its structured
`AskUserQuestion` interaction. Pi uses RPC and supports extension confirmation,
selection, input, and editor dialogs. Pi has no built-in tool approval prompts.

Codex uses a local App Server over stdio. It uses the session profile's
`CODEX_HOME`, the selected model and effort, and the provider's configured
approvals and sandbox. Chat supports one-time command and file-change approvals.

Antigravity CLI uses ACP v1 over stdio. Sign in using `agy` before starting Chat.
Chat shows one-time tool approvals offered by ACP and applies explicitly
selected model settings when advertised by the server. The ACP model catalogue
may be smaller than the CLI catalogue. An unavailable selection prevents Chat
from starting the turn.

For attachments, interactive terminal tools, agent menus, or unsupported
permission and elicitation flows, stop the session and resume it in CLI.

Chat uses the same Inbox as CLI. An incoming request stays queued until the user
chooses **Execute Request**, or until the available session can accept it under
**Deliver Inbox Requests Automatically**. Automatic delivery waits while the
composer contains a draft. Agents send replies through the existing collaboration
broker, including Pi's existing reply extension.

## Retention and restart

Store keeps the newest 512 Chat display records and up to 4 MiB of display text
and associated fields per session. Individual assistant and tool records are
limited to 128 KiB. Pending decisions remain visible until resolved. These limits
apply to Orchestra's display. Each agent manages its own conversation history.

Accepted input, completed responses and tool results, and clean shutdowns are
saved to the workspace file. After a crash the in-flight response may be
incomplete. Reopening restores display history with any unfinished records marked
interrupted and no pending approval controls. Orchestra never replays submitted
prompts or approvals. Selecting a restored Chat session lets you read its history
before explicitly resuming it.

Chat processes stop when Orchestra quits, including when **Keep Sessions Running
After Quitting** is enabled. CLI sessions continue to follow that preference.
Chat uses process-local pipes owned by TerminalSession. The session-host protocol
is unchanged.

## Verification

`go test -race ./...` uses isolated fake CLIs and a local test broker.
`npm --prefix frontend test` checks snapshot reconciliation and sanitized Markdown.
For native QA, use `make demo` or launch a build with the isolated state, shell and
PATH created by `python3 scripts/visual-fixture.py /tmp/orchestra-chat-visual`.
Use the fake agents in light, dark, and a custom theme with a compact window and
long labels. Verify keyboard focus, tool expansion, permission decisions and
switching after a stop.

### Manual testing with real agents

Use a disposable repository and accounts authorized for manual testing. Record
the CLI version for each agent. For each agent:

1. Start in Chat with the intended account, model and effort. Send a short prompt
   that returns Markdown and a code block in multiple chunks.
2. Ask the agent to read a scratch file. Expand the tool row and verify the args
   and result. Trigger a tool that requires the agent's permission, or use a Pi extension
   that calls `ctx.ui.confirm`. Deny once, then try again and allow once.
3. Interrupt a longer turn and send a follow-up. Check that an agent error is
   visible and the session can accept another turn.
4. Ask the agent to remember a short marker. Stop, switch to CLI and resume.
   Ask for the marker, then switch back to Chat and verify the same identity.
5. Queue an Inbox request with automatic delivery disabled and verify it waits.
   Execute it and check the sender receives the reply. Repeat with automatic
   delivery enabled and a draft in the recipient's composer.
6. Quit with background sessions enabled. Reopen, check the saved display,
   and verify that the Chat process only starts when resumed.

Protocol references: [Claude Code CLI](https://code.claude.com/docs/en/cli-reference),
[Claude Agent SDK control protocol](https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/query.py),
[Pi RPC](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/rpc.md),
[Codex App Server](https://developers.openai.com/codex/app-server),
and [Antigravity ACP](https://antigravity.google/docs/ide/extensions/acp/).
