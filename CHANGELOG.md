# Changelog

What's new in each Orchestra release. Download the latest from
[GitHub Releases](https://github.com/theorchestradev/orchestra/releases/latest), or
let Orchestra update itself when you ask it to.

## 0.54.0 — 2026-12-13

### New

- Run the Bot on the Antigravity CLI with your Google sign-in. Choose it in
  **Settings → Bot → Access**, along with any model the CLI offers. The Bot
  keeps only its own computer: Antigravity's commands, file access and web
  tools are denied, and it cannot use connectors yet.

### Changed

- **Settings → Bot → Access** now chooses the agent that runs the Bot:
  Claude Code, Codex or Antigravity CLI. Your current choice carries over.

### Fixed

- The Chat model menu stays inside the window and scrolls, so a long model
  list no longer hides its last models and efforts.

## 0.53.0 — 2026-12-13

### New

- Connect Jira Cloud as a read-only Work Items source. Each workspace
  stores its site, account email and API token in the system keychain, and
  a source lists one project's issues, optionally narrowed by JQL. **Work
  on** starts a session with the issue, its comments and its key for the
  branch name.
- Messages you send while the Bot replies wait in a queue and go out one
  per reply. Edit, remove or send a queued message now; ⌘Enter stops the
  reply and sends the draft.
- Attach images to Bot messages by dropping, pasting or choosing them. The
  Bot's model sees them along with your text.

### Changed

- Attached images show as thumbnails and other files as chips in Chat and
  in sent messages. Click one to open it.

### Fixed

- Board columns keep the page's height and scroll their own cards, so a
  column with many sessions no longer stretches the Board.

## 0.52.0 — 2026-12-12

### New

- Open or close Web Inspector for the current page from the Browser toolbar
  on macOS and Linux.

### Changed

- The Board groups sessions into **Ready**, **Running**, **Needs you**, and
  **Stopped**. Pull request numbers and states appear on session cards.

### Fixed

- Align Browser controls with the sidebar toggle and standardize spacing
  in the **Changes**, **Files**, and **PR** panels and in the status bar.

## 0.51.1 — 2026-12-11

### Fixed

- The OpenAI-powered Bot can use connected ChatGPT apps such as Gmail.
  Enable the app in **Settings → Bot → Access**. Write actions ask for
  approval, and scheduled tasks can only read.

## 0.51.0 — 2026-12-11

### New

- Use your enabled Codex MCP servers with the OpenAI-powered Bot. In
  **Settings → Bot → Access**, choose which servers the Bot can use. The
  Bot reuses each server’s existing authentication, asks before running tools
  that aren't marked read-only, and limits scheduled tasks to read-only tools.

## 0.50.0 — 2026-12-11

### New

- In **Settings → Bot → Access**, choose Anthropic or OpenAI and select a
  model for each provider. OpenAI uses the ChatGPT account signed into
  Codex. Anthropic remains the default and uses Claude Code.

### Changed

- The bot hides tool calls by default. Turn on **Debug Mode** in Bot
  settings to show tool calls and results. Approval requests stay visible.
- Bot settings show the five newest Journal entries. **Open Journal
  Folder** opens the full Markdown journal in your file manager.
- Drag browsers and file previews alongside sessions in the workspace
  sidebar. Browser order is saved, and file previews keep their positions
  while open.

### Fixed

- The separator below the **Changes**, **Files**, and **PR** tabs is
  transparent, matching the other sidebar separators.

## 0.49.0 — 2026-12-09

### New

- Click **Load image** to show HTTPS images in session Chat and bot Markdown
  replies. Session Chat can also show supported images saved inside the
  session folder, and the file preview can open those images directly.

### Changed

- Tables in session Chat and the bot size to their content and scroll
  horizontally when needed. Headers stand out and alternating row backgrounds
  make comparisons easier to read. The bot also renders LaTeX like session Chat.
- The document's maximize button is now on the left, matching the deck.
- Close browsers and file previews from their sidebar context menus.

### Fixed

- The deck toolbar shares the slide area's background. The divider between
  the conversation and the document or deck is gone, and the sidebar and
  status bar separators are transparent.

## 0.48.3 — 2026-12-08

### Fixed

- The bot mascot in the sidebar is back to the size of the other sidebar icons,
  so the bot row no longer stands taller than Search, Automations and Board.

## 0.48.2 — 2026-12-08

### Changed

- Bot mascots are 50% larger in Chat, the details panel, the sidebar and the
  mascot picker. The images now appear on transparent backgrounds.

## 0.48.1 — 2026-12-08

### Fixed

- The Bot's message field now floats over the conversation with the same
  translucent backdrop as the session Chat composer, so messages scroll behind
  it instead of ending at a hard edge.

## 0.48.0 — 2026-12-07

### New

- Choose from ten bot mascots in **Settings → Bot**. The bot uses its regular
  icon until you choose a mascot, and shows its name below its avatar in Chat.

### Changed

- The button that expands slides and hides the conversation is now on the left
  side of the deck toolbar.

### Fixed

- Changing the Claude Code model before the first message in a new deck keeps
  the session usable. After the first turn, model changes resume the conversation
  with its history.

## 0.47.0 — 2026-12-07

### New

- Slides have a floating **Properties** panel to edit the selected element's
  text, typography, position, size and appearance.
- **Comment** on a slide element to add a change request about it to the
  session's prompt, ready for you to review and send.
- When a connector tool would change something, such as sending an email or
  creating an event, the bot asks you to allow or deny that action instead of
  refusing it. Routines stay read-only.
- Click a bot routine to view and edit its title, prompt and repeat interval.

### Changed

- Swiping between workspaces in Arc Mode needs a longer, firmer gesture.

### Fixed

- In Arc Mode, the workspace header stays in place while its sessions scroll.
- **Open in External Browser** opens local HTML pages, uses your default
  browser on macOS, and shows an error when it can't open the page.
- Opening the bot no longer shows a focus ring on its header.

## 0.46.0 — 2026-12-07

### New

- Chat renders LaTeX math written between `$` or `$$`, including matrices and
  determinants. Math inside code stays literal, and prices or shell variables
  such as `$5` or `$HOME` stay plain text.

### Fixed

- Switching a session from CLI to Chat keeps the rebuilt conversation history
  instead of leaving an open Chat empty.
- The bot's conversation scrollbar sits at the edge of the view.

## 0.45.0 — 2026-12-06

### New

- Switch the current session between Chat and CLI with **Shift+Command+S** on
  macOS or **Ctrl+Shift+S** elsewhere. Chat imports the existing conversation
  from supported agents when their history is available.

### Changed

- The bot opens at the newest 40 messages. Scroll up to load earlier messages
  while keeping your place in the conversation.
- The workspace add menu groups sessions, terminals and browsers separately
  from documents, decks and the scratchpad.
- Text fields turn off automatic spelling corrections and suggestions by default.
  The bot's one-line composer now aligns with the send button.

### Fixed

- **Open in External Browser** handles web addresses containing characters such
  as parentheses and semicolons.

## 0.44.0 — 2026-12-06

### New

- Group sidebar sessions by status or pull request state. Outside Arc Mode, choose
  Project for the original layout, or None to list sessions across workspaces.
- Open local HTML files in Browser views, including their relative assets. Agents
  can open pages and local previews in their workspace with `orchestra browser open`.

### Changed

- Slide exports show progress and completion feedback, with actions to open the
  exported file or reveal it in its folder.

### Fixed

- **Create Session** is enabled again when running on **This Computer**. The remote
  folder requirement now applies only when a remote host is selected.

## 0.43.0 — 2026-12-06

### New

- **Remote sessions over SSH.** New Session has a **Run On** menu with the hosts in
  your `~/.ssh/config` (including `Include` files). Pick a host and a **Remote Folder**
  to run Claude Code, Codex or a shell there. Orchestra uses your own `ssh`, so keys,
  the agent, `known_hosts` and jump hosts just work and no credentials are stored.
  The agent runs in tmux on the host, so it keeps going when the connection drops or
  Orchestra quits; Orchestra reconnects automatically and offers **Reconnect** when
  you reopen it. New Session checks that tmux, the folder and the agent's CLI exist on
  the host first. Worktrees, Changes, Files, profiles, chat and agent status are not
  available for remote sessions yet.
- **Windows.** Orchestra now builds for Windows x64. Sessions run in a ConPTY through
  Git Bash from Git for Windows, plain terminals open PowerShell, keys are kept in
  Windows Credential Manager, **Keep Sessions Running After Quitting** works, and the
  app updates itself. The Windows build is not code-signed yet; see
  [docs/windows.md](docs/windows.md).
- Paste screenshots and other images straight into the chat composer with
  **Command+V**. Pasted images are saved outside the worktree and removed when the
  session closes.

### Fixed

- Closing a session with **Remove the worktree** no longer fails when the worktree
  folder was already deleted. Orchestra prunes the stale worktree and deletes the
  branch only if it is merged.

## 0.42.1 — 2026-12-06

### Changed

- The bot panel has a compact identity header and shows its computer above routines,
  without an outer divider. Computer and conversation controls are grouped under
  **Controls**. The conversation pill animates into the expanded avatar and name
  when opening the panel, and back when closing it. **Command+Shift+B** toggles the
  bot panel while viewing the bot.
- **Memory**, **Journal** and **Access** now live in **Bot Settings**. Access brings
  together the model selector and connectors; Settings search finds the new sections.

## 0.42.0 — 2026-12-05

### New

- **Bot** is a personal assistant that chats through Claude Code. Open it from the
  sidebar or with **Open Bot** in the command palette, and give it a name, color, system
  prompt and model in **Bot Settings**. Replies stream in with rich cards, buttons and
  forms.
- The bot has its own Linux computer: a virtual machine with a persistent disk and a
  desktop you can watch and control. It runs on Apple Silicon and Intel Macs, and on
  Linux with QEMU and KVM, with a clear message when something it needs is missing.
- The bot keeps a **Memory** of one Markdown file per fact and a daily **Journal**, both
  in `~/.orchestra/Bot` and editable from its panel. The journal keeps 90 days.
- The bot can schedule reminders and checks that run while Orchestra is open, and can
  read your claude.ai connectors when you allow it. Unread replies show a badge on the
  Dock icon.
- **Show Bot in Sidebar** in Settings hides or shows the bot.
- Work Items, Reviews, the Scratchpad, sessions and folders can be dragged into any
  order in the workspace sidebar.

### Changed

- Automations lists scroll at the window's edge.
- Updated dependencies.

## 0.41.0 — 2026-12-05

### New

- **Session folders** group sessions inside a workspace. Choose **Folder** from a
  workspace's **+** menu, then drag a session onto the folder or use **Move to Folder…**
  in its context menu. Folders can be collapsed, renamed and deleted; deleting a folder
  moves its sessions back to the workspace without stopping them.

### Changed

- A new chat starts with the message box centered in the view, and it moves to the
  bottom once the conversation begins.
- Dragging files over the chat message box highlights it and shows **Drop files to
  attach**.
- The chat message box no longer autocorrects or autocapitalizes what you type.
- A document's outline card is more compact and more translucent.

### Fixed

- A Codex chat that was opened but never sent a message starts a new conversation
  instead of failing to resume one.
- Agent error output in chat no longer shows raw terminal color codes.

## 0.40.0 — 2026-12-04

### New

- **Settings → Chat Interface → Show Tool Calls** lists the agent's tool calls in chat.
  They are hidden by default.

### Changed

- The chat message box floats over the conversation with a translucent field, and
  agent replies have roomier line spacing.
- Decks and documents have no right side pane. Deck and document agents first say what
  they will write, and decks open with a cover slide that does not count toward the
  slides asked for.
- A document's outline is a column of marks on its left edge, one per heading, with the
  current section highlighted. Point at the marks to see the headings and jump to one.
- In Arc mode, workspace spaces have no circle behind them. The selected space keeps
  its dot, and hover shows the same rounded highlight as other buttons.

### Fixed

- On Linux Wayland, maximizing a restored window fills the screen instead of only
  moving the window to the top-left corner.

## 0.39.0 — 2026-12-03

### New

- Chat has a new message box. Attach files with **+** or by dropping them on it, and
  the agent reads them from their paths. Choose the model and effort from the box;
  the conversation continues with the new choice.
- Decks export to PowerPoint as well as PDF from the new **Export** menu, one picture
  per slide, on macOS. Documents export to Markdown or PDF from the same menu.
- **Maximize** gives a deck or a document the whole session, hiding the conversation
  until you restore it.

### Changed

- Decks and documents have no header bar. Their buttons float over the view, and the
  slide list and the outline float as cards you can hide.
- The highlighted slide follows the slide you are viewing instead of the last slide
  the agent wrote.
- Chat no longer shows the notice bar or the **Switch to CLI** and **Open in** buttons.
  Use the command bar (⌘K) for **Switch to CLI** and **Open in**.
- Chat, slide lists and documents scroll without a visible scrollbar.

## 0.38.0 — 2026-12-03

### New

- Decks are slide presentations an agent builds beside its conversation. Create one
  from the workspace **+** menu with **New Deck** and describe the goal and style in
  the chat. The agent writes one HTML file per slide under `orchestra-outputs/`, and
  the slides follow it as it writes. Edit text and formatting, move, resize, delete
  and reorder slides with undo, present the deck full screen, and on macOS download
  it as a PDF.
- Documents are Markdown files an agent writes beside its conversation. Create one
  with **New Document**; its blocks appear as the agent writes them. Edit the text in
  place with a formatting toolbar and an outline, and download the document as
  Markdown or as a paginated PDF. Saving rewrites only the parts you changed and
  refuses when the agent changed the file meanwhile, so neither edit is lost.
- Decks and documents open in Chat when the agent supports it. Agents that accept
  neither system instructions nor a first message cannot create them. The sidebar
  marks decks and documents.
- Markdown files opened from Files show rendered by default, with a **Preview** /
  **Source** toggle (⌘E). Remote media never loads, and only web and mailto links
  open, in the external browser.

### Changed

- Claude's Chat runs in auto permission mode like its CLI, asks the agent's questions
  one at a time, and can allow a tool for the rest of the session.

## 0.37.0 — 2026-12-01

### New

- Gold is the default app icon. Choose Gold or Octopus in **Settings → Appearance**.
- The PR tab remembers multiple pull requests associated with a session, including
  earlier pull requests after merges, branch reuse and branch switches. Current
  branch pull requests appear first, with earlier ones available in the same tab.
- Running Pi sessions show their context usage in the status bar. Unavailable
  readings are shown as unavailable, and compaction or conversation changes clear
  stale readings.

## 0.36.0 — 2026-11-30

### New

- Browser views show web pages inside a workspace, next to its sessions. Create one
  from the workspace **+** menu or **New Browser** in the command bar, then enter a
  local development address such as `localhost:3000` or any web address. Each view
  has its own history, back, forward, reload and **Open in External Browser**
  controls, and keeps its page loaded while you switch to sessions. Orchestra
  restores each view's last address after restarting.
- Pages run in an isolated native web view with no access to Orchestra. Links that
  open new windows open a new Browser view, and other link types offer to open
  externally. Website data lasts until Orchestra quits.

## 0.35.1 — 2026-11-30

### Changed

- Switch a session between Chat and CLI with the button beside **Open in**. A running
  session restarts in the same conversation. **Stop Session** is in the session menu.

### Fixed

- Claude Code replies no longer appear twice in Chat, with the first copy marked
  Interrupted.

## 0.35.0 — 2026-11-30

### New

- Choose Chat or CLI independently of the agent, with CLI remaining the default.
  The shared Chat interface supports Claude Code, Codex, Pi and Antigravity, with
  streamed responses, tool activity, permission requests, interruption and
  recoverable conversation history.

## 0.34.0 — 2026-11-30

### New

- Configure branch names in **Settings → Source Control → Branch Naming**, with
  workspace overrides, preset formats and custom templates using username, issue
  identifier, title and type. New Session and Work on preview the branch and
  worktree folder and let you edit the branch before creation.
- **Go to** finds sessions linked to a GitHub issue number or Linear issue key.
- Sessions track changes to their associated checkout. Shared worktrees show a
  warning, and Changes, pull requests and Open in follow the associated checkout.

### Changed

- The automation editor follows the Settings layout and appearance.

### Fixed

- Dedicated Cursor profiles isolate CLI credentials on macOS and Linux. Sign in
  again in **Settings → Profiles** to use a dedicated account. Existing conversations
  keep their original authentication environment; **Start New Conversation** uses
  the dedicated account.

## 0.33.0 — 2026-11-29

### New

- Automations can repeat at a fixed interval, such as every 30 minutes or every 2 hours,
  instead of at a time of day. Choose **Repeat at an interval** in the Trigger. The
  shortest interval is 5 minutes, and runs missed while Orchestra was closed run once
  when it reopens.
- `orchestra automation create` and `update` accept `--every`, such as `--every 30m`
  or `--every 2h`; `--every off` returns to the time-based trigger.

## 0.32.0 — 2026-11-16

### New

- Sort Work Items and Reviews by ID, title, assignees, status or last update. Choose a
  column header to sort by it, and choose it again to reverse the order.
- Linear issue details show every comment, and **Work on** includes them in the prompt
  so the agent has the whole discussion.

### Fixed

- GitHub issues and pull requests with labels load again in Work Items instead of
  showing "Invalid GitHub response."

## 0.31.0 — 2026-11-15

### New

- Edit a Linear issue's status, assignee and labels directly in Work Items. Statuses
  follow the team's workflow, assignees come from active team members, and labels
  include the team's and workspace's labels. Editing requires a Linear API key with
  write access.

### Changed

- The Board always uses the full available width.
- Settings keeps its comfortable reading width even when Full Width Pages is on.

### Fixed

- With Translucent Window on, the Changes pane uses the same tint as the sidebar.

## 0.30.1 — 2026-11-15

### Changed

- The Board adds a **Needs you** column for sessions waiting for your input, between
  In progress and In review. A session waiting for input or with a working agent
  stays out of In review even when its pull request is open; a merged or closed pull
  request still moves it to Done.

### Fixed

- The Board follows the same content width as other pages unless Full Width Pages
  is on.
- With Translucent Window on, the Board and Settings now show the window's
  translucency instead of an opaque background. Cards and dialogs stay opaque.

## 0.30.0 — 2026-11-15

### New

- **Board.** A new Board in the sidebar shows every agent session across your
  workspaces in To do, In progress, In review and Done columns. Sessions move to In
  review when their branch has an open or draft pull request, and to Done once it is
  merged or closed. Each card shows the branch, workspace and the agent's live
  activity; select one to open the session. Filter by workspace or start a new
  session from the Board.
- Settings → Sidebar → Show Board in Sidebar hides or shows the Board entry, which
  sits below Automations.

### Changed

- In workspace settings, the Linear source form opens only when you add or edit a
  Linear source.

## 0.29.0 — 2026-11-15

### New

- **Interface font size.** Settings → Appearance → Font size offers Smaller, Small,
  Default, Large and Larger. Changes apply immediately; terminal text keeps its own
  font size setting.

### Changed

- Workspace settings save as you change them, without a Save button.
- A session's profile now shows as a small badge on the agent icon in the sidebar.
  Hover it to see the profile's name.
- Linear sources in Work Items show the Linear logo.
- **Work Items and Reviews in workspace settings.** A workspace's settings now group
  its sources under Work Items (GitHub issues and Linear) and Reviews (GitHub pull
  requests). Each repository's issues, each repository's pull requests and each
  Linear source has its own switch to show or hide it; hidden sources keep their
  configuration. Reviews now appears whenever a repository's pull requests are shown,
  even with no Work Items.
- Sessions started from Work on, Review or Resolve Conflicts keep their link to the
  item after upgrading; earlier links are converted when the workspace opens.

## 0.28.0 — 2026-11-14

### New

- **Workspace settings in Settings.** Open workspaces now appear below the global
  settings sections, using the same emoji or icon as the sidebar. Select one to
  manage its name, description, emoji, repositories, default agent, profile and
  Linear integration in structured settings groups.

### Changed

- **Edit Workspace…** opens Settings directly at the chosen workspace. Save its
  details without leaving Settings, using Save or Command-Return (Ctrl-Enter on Linux).

## 0.27.1 — 2026-11-14

### Changed

- Configure Linear directly in Edit Workspace instead of the global Settings.
  Each workspace now has its own connection, API key and sources. Existing sources
  are preserved; reconnect Linear separately in each workspace after upgrading.

### Fixed

- Closing Settings with Escape no longer sends the key to the session behind it,
  preventing an active agent from being interrupted. Escape still clears a Settings
  search before closing the page.
- Command-Return in Edit Workspace saves the workspace instead of submitting an
  embedded Linear form.

## 0.27.0 — 2026-11-14

### New

- **Browse Linear alongside GitHub.** Connect a personal Linear API key in
  Settings → Integrations and add team or project sources to a workspace.
  Work Items combines both providers with source, assignee and text filters.
- **Start sessions from Linear issues.** Read issue details, choose an execution
  repository and use Work on with the existing agent, model and worktree choices.
  Linked sessions follow the issue across repositories and sources. Linear access
  is read-only; keys are stored in the system keyring.
- Switch between multiple current pull requests for a session's branch in the
  PR pane to inspect their checks and activity.

### Fixed

- Antigravity sessions capture their conversation ID while running, preserving
  resume support when stopped before the CLI exits on its own.
- Page backgrounds respect the window translucency setting.
- Escape leaves Settings when its search field is empty.
- Review rows have more consistent spacing.

## 0.26.0 — 2026-11-11

### New

- **Review automation runs.** Each automation now has its own page with
  Configuration and Runs tabs. Inspect persistent launch history, open linked
  sessions, read the original prompt or clear records without deleting sessions.
  Run history tracks session launches, not completion of the agent's task.
- **Manage automations from the CLI.** Create, list, inspect, update, enable,
  disable, run and delete automations through the app. New automations are disabled
  by default; schedules support recurring weekdays and one-time dates.
- Optionally show Work Items and Reviews counts in the workspace sidebar.

### Changed

- Settings, Work Items, Reviews, Automations and Scratchpad share a centered page
  layout. Enable **Full Width Pages** in Settings → Appearance for more space.
- Automation history survives session deletion. Existing automations retain their
  last known run, without an original configuration snapshot.

## 0.25.0 — 2026-11-10

### Changed

- **Settings now fills the window.** Settings replaces the workspace sidebar and
  main content with its own navigation. Use Back or Escape to return without
  restarting your terminals.
- Related settings are organized into named sections with separate rounded cards,
  using the selected theme. Profiles, usage limits, shortcuts and status bar groups
  follow the same layout.
- The Settings sidebar shares the workspace sidebar's width and resize behavior.
  Its divider appears only when hovered.

## 0.24.0 — 2026-11-09

### New

- **Start automations from templates.** Choose from six ready-made schedules for
  repository reviews, bug finding, test coverage, weekly changelogs, documentation
  checks and dependency health. Customize the prompt and schedule before saving.
- **Keep errors visible when needed.** Enable Dismiss Errors Manually in Settings
  to keep error messages open until you close them.

### Changed

- Error messages dismiss automatically after five seconds by default.
- Automation editor controls now match Settings, and the empty state provides
  templates alongside the option to create an automation from scratch.
- Window resize borders have clearer hover highlights.
- Updated Vite to 6.4.5.

## 0.23.0 — 2026-11-09

### New

- **Manage sessions from the CLI.** Rename a session with `orchestra session
  rename SESSION_ID --name NAME`, or stop and remove it with `orchestra session
  close SESSION_ID`. Closing a session preserves its worktree.
- **Choose a workspace from the CLI.** Session creation, renaming and closing
  accept `--workspace ID_OR_NAME`, using a workspace ID or exact name. Ambiguous
  names require an ID. Creating a session in another workspace uses that
  workspace's last New Session repository, or its first available repository,
  unless `--repository` is supplied.

### Changed

- Automations uses a robot icon in the sidebar, page header and command bar.

## 0.22.0 — 2026-11-04

### New

- **Search individual settings.** Find controls by name in Settings and jump
  directly to them, including status bar items and keyboard shortcuts.

### Changed

- **Changes compares against the branch's merge base by default.** It includes
  committed, staged, unstaged and untracked changes, using an open pull request's
  base branch when available or the local default-branch reference otherwise.
  The comparison selector still offers the original session baseline.
- Changes refreshes automatically while visible, and the status bar follows the
  actual checked-out branch, including detached HEAD.
- Settings has a wider sidebar, and work item and review pages use styling
  consistent with Automations.

## 0.21.0 — 2026-11-03

### New

- **Choose how agents create sessions.** `orchestra session create` accepts
  `--model` and `--effort`, reads the prompt from `--prompt-file` or `--stdin`,
  and can give the session its own branch and folder with `--worktree`,
  `--branch` and `--base`. A repeated `--request-id` returns the same session
  instead of creating another.
- **Let Agents Start Sessions.** Turn this on in Settings so an agent can start a
  session it creates with `orchestra session create --start`. It is off by
  default, and up to 5 such sessions can run per workspace.

### Changed

- `orchestra session list` also reports each session's repository ID, model,
  effort and status.
- CLI commands reject options they do not use instead of ignoring them. This
  removes the undocumented `--text` and `--file` from `session create`; use
  `--prompt` or `--prompt-file`.
- `orchestra session create` no longer requires a prompt, and an unknown agent's
  error lists the available agents.

### Fixed

- Aider, Amp and Kimi sessions can be created from the CLI. These agents do not
  accept an initial prompt, which the CLI used to require.
- `--help` at the end of a CLI command shows the help.

## 0.20.0 — 2026-11-03

### New

- **Rounded Viewport.** Enable it in Settings → Appearance to inset main screens
  with a themed border and rounded corners. It is off by default.

### Changed

- Terminal scrollbars are hidden, and terminal action buttons have more space
  from the edge of the viewport.

## 0.19.0 — 2026-11-03

### New

- **Search from the sidebar.** Open Search above Automations to bring up the
  command bar directly in Go to mode. The entry shows the platform shortcut.
- **Choose which global entries appear in the sidebar.** Settings → Sidebar
  lets you show or hide Search and Automations. Both are shown by default.

### Changed

- Window translucency follows the selected opacity setting.

### Fixed

- Cursor CLI installs the Orchestra skill in its global skills folder when no
  custom skill folder is configured.

## 0.18.0 — 2026-11-02

### New

- **Automations.** Open Automations at the top of the sidebar to schedule an agent
  and prompt for a workspace repository. Run once, every day or on selected
  weekdays, and manage schedules from the global list. Creation and editing group
  the schedule under Trigger and the agent, repository and prompt under Action.
- **Run an automation now.** The automation's options menu offers Edit, Run Now
  and Delete. Run Now creates an extra session without changing the schedule.
  Orchestra must be open to start scheduled runs; missed occurrences run once
  when the app reopens.
- **Create sessions from the CLI.** `orchestra session create --agent AGENT
  --prompt TEXT` saves a new session in the calling session's workspace without
  starting an agent. Optional `--name` and `--repository` select its name and
  repository.

## 0.17.0 — 2026-11-02

### New

- Sessions for Cursor CLI, GitHub Copilot CLI, Aider, Goose, Qwen Code, Kiro CLI,
  Factory Droid, Kimi Code CLI and Amp, bringing the agent catalog to 20.
  See [agent support](docs/agents.md) for requirements and capability differences.
- Activity hooks and conversation capture for the new CLIs where supported,
  model selection through catalogs or explicit model IDs, and isolated Cursor
  accounts in Settings → Profiles.

### Changed

- Agent adapters share model, effort and account capabilities in `agentSpec`.
  Model catalogs use the selected profile's account.

### Fixed

- Live background sessions retain their plugin and settings files when Orchestra
  reconnects. Stale activity files are still removed.
- Amp follows explicit thread switches, and Copilot keeps working through
  recoverable errors. Qwen classifier denials are distinguished from approval waits.
- Grok receives initial GitHub prompts. New Claude, Pi and Grok conversations
  get fresh IDs, and prompts that begin like flags stay literal text.
- OpenCode and Kilo clear old approval waits when starting a new root conversation.
  Launch overlays survive shell startup, and Cursor skill copying respects a
  custom Default config folder.

## 0.16.1 — 2026-11-01

### Changed

- **A simpler status bar.** Changes / Files and Theme are no longer in the
  status bar; use ⇧⌘B and the command bar instead. Agent usage is now the last
  item on the right.
- **See which sessions are working, waiting, running or have messages.**
  Hovering those counts or Inbox in the status bar lists the sessions under
  each workspace.

## 0.16.0 — 2026-11-01

### New

- **A default agent for each workspace.** Edit Workspace → Default Agent
  overrides the Default Agent setting for that workspace. New Session, the
  command bar, Work Items, Reviews and Resolve conflicts preselect it, together
  with the workspace's profile.
- **Choose what the status bar shows.** Settings → Status Bar hides or shows
  the status bar and each of its items, and reorders them on either side.
- **Keep the computer awake while sessions run.** An optional General setting
  keeps the computer from sleeping while Orchestra is open and a session is
  running. The display can still turn off.

## 0.15.1 — 2026-10-31

### Changed

- **Repositories are named after their folder.** Edit Workspace → Repositories
  shows each name as text instead of a field to rename it.

### Fixed

- **The status bar no longer overlaps itself.** With a long session name, the
  session's activity stays readable and the other items shorten instead.

## 0.15.0 — 2026-10-31

### New

- **Workspaces with several repositories.** Projects are now workspaces, and a
  workspace can hold more than one local repository. Add, rename and remove them
  in Edit Workspace → Repositories, or with Add Repository… in the workspace's
  menu. Removing a repository keeps its folder on disk.
- **Pick the repository for a new session.** When a workspace has several
  repositories, New Session asks which one to use and remembers your last
  choice. A session keeps its repository: its folder, worktree, Files, Changes
  and PR tab all follow it, and the sidebar and status bar show its name.
- **Reviews.** Pull requests now have their own view beside Work Items, in the
  sidebar, the command bar and the Startup View setting. Review and Resolve
  conflicts start there.

### Changed

- **Work Items lists issues from every repository.** Issues & PRs is now Work
  Items, showing the issues of each GitHub repository in the workspace. Filter
  by source, status and assignee; when one repository fails to load, the others
  still show.
- **`orchestra session list` reports `workspaceID`** instead of `projectID`, and
  includes each session's repository.
- **Text fields no longer autocorrect or capitalize** names, branches and
  searches.

### Fixed

- **Editing a name selects it,** and closing a dialog no longer takes focus
  from the next one.

### Upgrading

- Orchestra turns each project into a workspace with one repository the first
  time it opens, keeping sessions, worktrees, Scratchpad, profiles and settings.
  The previous state file is kept as `~/.orchestra/state.bkp.json`, because
  earlier versions cannot read the new format.

## 0.14.0 — 2026-10-25

### Changed

- **A new app icon.** Orchestra's icon is now an octopus conducting its own
  orchestra.
- **Dialogs show their Command-Return shortcut.** The button that
  Command-Return clicks shows ⌘↩ (Ctrl+Enter on Linux).

### Removed

- **The App Icon setting.** Settings → Appearance no longer offers White and
  Black icons; Orchestra always uses the new icon.

## 0.13.0 — 2026-10-25

### New

- **Readable branch names for worktree sessions.** New worktree sessions get a
  branch named after the session, such as `orchestra/32-fix-login` for a Work on
  session, instead of an ID. The worktree folder follows the branch name.
  Existing branches and folders are never reused: the name gets `-2`, `-3` and
  so on.
- **Choose the branch name and where it starts.** New Session lets you type a
  branch name and pick the branch to start from.
- **CI checks in the GitHub view.** A pull request's page shows the same checks
  as a session's PR tab, with durations, links and Copy for a failing check.
- **Reorder the session sidebar tabs.** Drag Changes, Files and PR, or move the
  focused tab with Option-Left and Option-Right.

### Changed

- **Pick the agent from a menu in New Session.** It starts on your default
  agent, and Create Session starts the session.
- **Confirm dialogs with Command-Return,** the same shortcut forms already use.

## 0.12.0 — 2026-10-25

### New

- **See a session's pull request and CI checks.** A PR tab next to Changes and
  Files shows the pull request for the session's branch, its checks grouped by
  result with their durations, and its reviews and comments. It refreshes while
  shown, faster while checks run. Copy a failing check to get its output,
  annotations and the end of its log, ready to paste into the agent.
- **Resolve merge conflicts on a pull request.** When GitHub confirms that a
  pull request conflicts with its base branch, the GitHub view and the PR tab
  say so. **Resolve conflicts** starts a new session that merges the base
  branch, resolves the files, runs the checks and pushes to the pull request.
- **Install with Homebrew.** `brew install --cask theorchestradev/tap/orchestra`
  installs Orchestra on macOS, and the cask follows each stable release.

### Changed

- **A tidier session menu.** The Open in apps are grouped in a submenu, Edit
  Session moves to the top, Move Up and Move Down leave the menu, and Close
  Session is marked as destructive.
- **Dialogs dim the whole window,** including the title bar, the same way
  Settings does.

## 0.11.0 — 2026-10-24

### New

- **Muse Code.** Start Muse Code sessions alongside the other agents. They use
  Muse's built-in auto-review permissions, report their status in the sidebar
  and resume where they left off. Profiles cannot choose a Muse account yet.
- **Reorder projects in Arc layout.** Drag a project's icon in the spaces bar
  to move it to another position.
- **Rename Session from the command bar.**

### Fixed

- **Dragging a project icon no longer quits Orchestra.** Releasing a dragged
  project icon over the window in Arc layout made the app crash.

## 0.10.0 — 2026-10-23

### New

- **Switch projects from the keyboard.** Shift+Cmd+Left and Shift+Cmd+Right
  (Ctrl+Shift+Left and Ctrl+Shift+Right on Linux) select the previous or next
  project, including from a terminal. In text fields the keys still select to
  the start or end of the line.

### Fixed

- **Terminal tools can ask for macOS permissions.** Commands run in a session,
  such as `osascript`, now show the macOS privacy prompt for Orchestra instead
  of failing silently.
- **Project icons in Arc layout.** Projects show their favicon in the Arc
  spaces bar, as they do in the sidebar.

## 0.9.0 — 2026-10-21

### New

- **Keep sessions running after quitting.** Turn on Keep Sessions Running After
  Quitting in Settings → General, and sessions you start keep running in the
  background when you quit Orchestra. When you open it again, they reconnect
  with their recent terminal output. The Quit dialog can still stop them. While
  Orchestra is closed, Inbox requests are not delivered and the orchestra CLI
  is unavailable.

### Changed

- **Identify opened files by worktree.** The sidebar and file viewer show the
  worktree branch or folder name, making files from different worktrees easier
  to tell apart.
- **Circular project selection in Arc layout.** The selected project indicator
  now follows the circular shape of its project icon.

## 0.8.0 — 2026-10-20

### New

- **Browse a session's files.** A Files tab beside Changes lists the session's
  project folder or worktree. Select a file to read it with syntax highlighting
  and line numbers in the center of the window; open files appear in the
  sidebar until you close them. Toggle it from View → Toggle Files, the command
  bar, or Shift+Cmd+E (Ctrl+Shift+E on Linux).
  ([#44](https://github.com/theorchestradev/orchestra/pull/44))

### Changed

- **Usage shows what is left.** The status bar and its popover now report the
  allowance left in each window, matching Settings → Usage. Refresh usage from
  the popover. ([#45](https://github.com/theorchestradev/orchestra/pull/45))
- **A clearer local branch notice.** When local main is behind origin, the
  notice now appears as a card in the bottom-right corner that explains why it
  matters, links to the setting and offers to keep main up to date. The
  Settings section is now called Source Control.
  ([#37](https://github.com/theorchestradev/orchestra/pull/37))

### Fixed

- **Claude Code sessions with no saved conversation.** When Claude Code cannot
  find the conversation it is asked to resume, the session now says so and
  offers Start New Conversation instead of only reporting exit code 1.
  ([#43](https://github.com/theorchestradev/orchestra/pull/43))
- **Removing a worktree session no longer freezes the app.** Other sessions
  and the interface keep responding while the worktree is deleted.
  ([#41](https://github.com/theorchestradev/orchestra/pull/41))

## 0.7.0 — 2026-10-19

### New

- **Run Cline, omp and Kilo.** Start sessions with three more agent CLIs. Each
  session shows when the agent is working or waiting for you, and continues its
  conversation when reopened.
  - **Cline** starts with tool approvals on; press Shift+Tab in Cline to approve
    everything. Orchestra adds status hooks to Cline's `hooks` folder that do
    nothing outside Orchestra and never replace hooks of your own.
  - **omp** (oh-my-pi) auto-approves reads and edits and asks before running
    commands. Choose its model and thinking level in New Session.
  - **Kilo** keeps its own permissions, which ask before risky commands.
    Choose its model in New Session.
- **Close the current session from the command bar.** Search for Close Current
  Session to close the session you're viewing.

### Changed

- **OpenCode sessions show their status.** The sidebar now shows when OpenCode
  is working or waiting for you, including while a permission prompt is open.
- **Fit more project spaces in the sidebar.** Crowded spaces use compact dots
  that scroll, keeping every space within reach.

## 0.6.0 — 2026-10-19

### New

- **Drop files into a terminal.** Drag files onto a session to insert their
  shell-quoted paths, ready to use in a command.
  ([#35](https://github.com/theorchestradev/orchestra/pull/35))
- **Keep your local main branch up to date.** Settings → Git & Source Control
  can fetch and fast-forward the local base branch when creating a session
  worktree. It skips branches with uncommitted changes or local-only commits.
  A notice offers to enable it when the local branch is behind.
  ([#36](https://github.com/theorchestradev/orchestra/pull/36))

### Fixed

- Use the arrow keys to navigate choices in New Session.
- The local branch notice opens the correct Git & Source Control setting.
- Settings → Usage preserves the selected profile.

## 0.5.0 — 2026-10-19

### New

- **See agent usage in the status bar.** Check the current session agent's usage
  and reset time, or the agent closest to its limit when no agent is selected.
  Click to see every agent in Detailed or Compact view. Hide it in Settings → Usage.
  ([#29](https://github.com/theorchestradev/orchestra/pull/29))
- **Choose a profile when starting from GitHub.** The **Work on** and **Review**
  popups now let you pick the profile for the new session.
  ([#25](https://github.com/theorchestradev/orchestra/pull/25))
- **Recognize projects by their icon.** The sidebar now shows favicons and app
  icons found in the project folder.
  ([#31](https://github.com/theorchestradev/orchestra/pull/31))

### Changed

- On macOS, **Settings** and **Check for Updates** are now in the Orchestra menu.

### Fixed

- Worktree options are only offered for project folders inside a Git repository.
  ([#27](https://github.com/theorchestradev/orchestra/pull/27))
- Settings → Usage now opens with the selected profile instead of always using Default.
  ([#29](https://github.com/theorchestradev/orchestra/pull/29))

## 0.4.0 — 2026-10-18

### New

- **Choose your Dock icon.** Settings → Appearance now offers Color, White and Black
  app icons on macOS. The Dock updates as soon as you choose one.
  ([#23](https://github.com/theorchestradev/orchestra/pull/23))
- **Initialize Git when creating a session.** If a worktree session cannot start
  because the project folder is not a Git repository, the error now offers
  **Initialize Git Repository** and explains that a first commit is still needed.

### Fixed

- **Switch spaces with consecutive trackpad swipes.** A new swipe now works even
  while momentum from the previous gesture is still settling.

## 0.3.1 — 2026-10-15

### Changed

- **New app icon.** Orchestra has a new icon, and the White/Black choice in
  Settings → Appearance is gone.
  ([#21](https://github.com/theorchestradev/orchestra/pull/21))

### Fixed

- **Open in WezTerm works on macOS.** The WezTerm window no longer closes right
  after it opens.
  ([#21](https://github.com/theorchestradev/orchestra/pull/21))

## 0.3.0 — 2026-10-14

### New

- **Use more than one agent account.** Profiles let sessions in the same project sign
  in to different Claude Code or Codex accounts, so you can keep work and personal
  usage apart. Add a profile in Settings → Profiles and choose **Log In**. Each
  project picks the profile its new sessions use, and the New Session dialog can pick
  another. Settings → Usage shows usage for each profile.
  ([#14](https://github.com/theorchestradev/orchestra/pull/14))
- **Open a session's folder in the app you use.** The **Open in** button at the top
  right of a session opens its worktree in your editor, terminal, Git tool or Finder,
  or copies its path. It remembers the last app you chose. The same actions are in the
  session menu and the command bar, and Settings → Terminal can hide the button.
  ([#13](https://github.com/theorchestradev/orchestra/pull/13))

## 0.2.0 — 2026-10-14

### New

- **Hear when an agent needs you.** Orchestra can play a chime when a session stops
  working and waits for your input, so you can leave agents running and do something
  else. It stays quiet for the session you're looking at, and agents that finish
  together share one sound. Turn it on in Settings → Agents.
  ([#8](https://github.com/theorchestradev/orchestra/pull/8))
- **Follow your system's light or dark mode.** Settings → Appearance → Mode now offers
  System, Light and Dark. System switches with macOS as it changes and is the default
  for new installs. ([#9](https://github.com/theorchestradev/orchestra/pull/9))
- **Choose your terminal font.** Settings → Terminal → Font lists the monospaced fonts
  installed on your computer, and open terminals switch right away.
  ([#10](https://github.com/theorchestradev/orchestra/pull/10))
- **See every keyboard shortcut.** Settings → Shortcuts lists them all, grouped by
  area, with the right keys for your platform.
  ([#11](https://github.com/theorchestradev/orchestra/pull/11))

### Fixed

- On Linux, Ctrl+Enter now saves descriptions and sends requests, as the labels in the
  app already said. ([#11](https://github.com/theorchestradev/orchestra/pull/11))

## 0.1.0 — 2026-10-13

The first public release.

- **Run any agent.** Claude Code, Codex, OpenCode, Pi, Mistral Vibe, Antigravity CLI,
  Grok Build or a plain shell, each in its own session and grouped by project.
- **Keep agents out of each other's way.** Each session can run in its own Git worktree
  and branch.
- **Let sessions work together.** Agents send requests to other sessions and share a
  project Scratchpad through the `orchestra` CLI. Nothing is typed into a terminal
  unless you choose to.
- **Review work without leaving the app.** Browse GitHub issues and pull requests,
  start a session from one, and review the changes each session made.
- **Make it yours.** Built-in and custom themes, in light and dark.
- **Available for macOS and Linux.** A signed and notarized app for macOS 13 or later
  (Apple silicon and Intel), and a build for Linux x86_64.
