<h1 align="center">Orchestra</h1>

<img width="1624" height="1061" alt="file-21b6f91d6892d81e16aa4fd210f9f691" src="https://github.com/user-attachments/assets/05a7f32e-a07a-445a-9b35-09bbe49bc167" />

<p align="center">
  A desktop app for running coding agents side by side in workspace-based terminal sessions.<br>
  <a href="https://github.com/theorchestradev/orchestra/releases/latest">Download</a> ·
  <a href="https://theorchestra.dev">Website</a>
</p>

- **Any agent:** Claude Code, Codex, OpenCode, Pi, Mistral Vibe, Antigravity CLI, Grok
  Build, Cline, omp, Kilo, Muse Code, Cursor CLI, GitHub Copilot CLI, Aider, Goose,
  Qwen Code, Kiro CLI, Factory Droid, Kimi Code CLI, Amp, or a plain shell, each in
  its own session. See [agent support](docs/agents.md) for CLI requirements and limitations.
- **Chat or CLI:** Claude Code, Pi, Codex and Antigravity CLI can use the shared [Chat interface](docs/chat.md).
  CLI remains the default. Set a default per agent or choose an interface per session.
- **Workspaces:** group the repositories you work on together, such as an app, its
  website and its docs. Each session works in one of them.
- **Worktrees:** every session can run in its own Git worktree and branch, so agents
  don't step on each other.
- **Sessions talk to each other:** agents send requests between sessions and share a
  workspace Scratchpad through the `orchestra` CLI. Nothing is typed into a terminal
  unless you choose to.
- **Work Items, Reviews and diffs:** browse the issues (Work Items) and pull requests
  (Reviews) of every GitHub repository in a workspace. Add read-only [Linear sources](docs/linear.md) and
  [Jira Cloud sources](docs/jira.md), filter issues by source, choose an execution repository and start a linked session. Review
  each session's [branch changes](docs/changes.md), including uncommitted edits.
  When the session's branch has multiple current pull requests, use the PR pane's
  selector to switch between their checks and activity.
- **Browser views:** preview a local development server or a website beside your sessions
  from the workspace **+** menu or **New Browser** in the command bar. See
  [Browser views](docs/browser.md) for isolation, storage and platform limits.
- **Session folders:** choose **Folder** from a workspace's **+** menu to group sessions.
  Drag a session onto a folder or use **Move to Folder…** in its context menu; choose
  **Outside folders** to move it back. Folders can be collapsed and renamed. Deleting
  a folder moves its sessions back to the workspace without stopping or deleting them.
- **App icon:** Settings → Appearance → App Icon switches between Gold (the default) and Octopus. The choice is saved and updates the running app icon immediately.
- **Interface font size:** Settings → Appearance → Font size offers Smaller, Small, Default, Large and Larger. Default preserves the original text sizes. Changes apply immediately and are saved; terminal text keeps its separate font-size setting.
- **Page layout:** Settings, Work Items, Reviews, Automations and Scratchpad use a centered column with Settings-style spacing. Turn on **Settings → Appearance → Full Width Pages** to use the wider layout.
- **Automations:** schedule an agent and prompt once or on selected weekdays from the global Automations menu. Choose a workspace, repository and time; Orchestra must be open. Missed occurrences run once when the app reopens. Every run creates a normal session. Create or open an automation on its own page, with a breadcrumb back to Automations. Switch between Configuration and Runs to edit its settings, view persistent run history, open a linked session, inspect the original prompt or clear the records without deleting sessions. History records launch results, not agent task completion; deleted sessions leave their run records intact. Earlier versions contribute only the last known run, with its original configuration unavailable.
- **Board:** see every session across workspaces in To do, In progress, In review and Done columns, moved by its pull request.
  Cards follow live activity automatically and open the agent’s session when selected.
- **Files:** switch the right sidebar between Changes and Files, browse the session's
  repository or worktree, and open files in the sidebar to read syntax-highlighted code
  in the central view.


## Install

Download the latest release:

- **macOS 13 or later:**
  [Orchestra-macos-universal.dmg](https://github.com/theorchestradev/orchestra/releases/latest/download/Orchestra-macos-universal.dmg)
  (Apple silicon and Intel), or with [Homebrew](https://brew.sh):
  `brew install --cask theorchestradev/tap/orchestra`.
- **Linux x86_64:** `Orchestra-…-linux-x86_64.tar.gz`. Needs GTK 3 and WebKitGTK 4.1
  (`libgtk-3-0 libwebkit2gtk-4.1-0` on Ubuntu 22.04 or later).
  The optional attention sound also needs GStreamer's good plugins (`gstreamer1.0-plugins-good`).

- **Windows 10 (1803+) or 11, x64:** `Orchestra-…-windows-x86_64.zip`, or
  [Orchestra-windows-x86_64.zip](https://github.com/theorchestradev/orchestra/releases/latest/download/Orchestra-windows-x86_64.zip).
  Unzip it anywhere you can write and run `orchestra.exe`. Needs
  [Git for Windows](https://git-scm.com/download/win), whose Git Bash runs sessions.
  The build is not code-signed yet, so SmartScreen may warn the first time.
  [Windows support](docs/windows.md) lists what is verified.

Orchestra updates itself from GitHub Releases when you ask it to.

Install the CLI of each agent you want to use and make sure it is on your shell's `PATH`.
For the GitHub views, install the [GitHub CLI](https://cli.github.com/) and run
`gh auth login`.

## Use

1. Add a workspace from an existing folder. Add more repositories from the workspace's
   **Add Repository…** menu item or in **Settings → Workspaces**. The workspace menu’s
   **Edit Workspace…** opens its settings directly.
2. Add a session, choose its repository and an agent. **Create a new worktree** is on by default and puts
   the session on a new branch under `~/.orchestra/worktrees/`. The branch is named
   `orchestra/<session name>` unless you choose another format in **Settings → Source
   Control → Branch Naming**, or for one workspace in its settings: identifier and title
   (`eng-123-fix-login-error`), `{username}/` or `{type}/` before them, or a custom
   format with `{username}`, `{identifier}`, `{title}` and `{type}`. Work items fill
   `{identifier}` with a GitHub number or a Linear or Jira key and `{title}` with their title;
   other sessions use the session name as the title. You enter the username and type
   yourself; Orchestra never reads or infers them. When a value is missing, the branch
   falls back to `orchestra/<session name>`. The worktree folder takes the branch name
   with `/` as `-`, and existing branches and folders get `-2`, `-3` and so on, so
   nothing is reused or overwritten. New Session and Work on show the branch and folder
   before creating them, and you can type another branch name there.
3. When you close the session, **Remove the worktree** deletes a clean checkout and
   keeps any branch with unmerged commits.

To run a session on another machine, choose a host under **Run On** in New Session and
enter a folder there. Orchestra lists the hosts in `~/.ssh/config` and connects with your
own `ssh`, so its keys, agent, `known_hosts` and jump hosts apply; it stores no
credentials. The remote machine needs `tmux` and the agent's CLI, signed in there; remote
sessions run Claude Code, Codex or a shell. The agent runs in a tmux session (on a private
`tmux -L orchestra` server) and keeps running when the connection drops or Orchestra
quits: Orchestra reconnects by itself after a dropped connection and offers **Reconnect**
after reopening, attaching to the same agent without starting it again. **Stop** ends it
on the remote machine. Remote sessions do not have worktrees, Changes, Files, profiles,
chat or agent status yet.

To use more than one Claude Code, Codex or Cursor account, add a profile in Settings → Profiles
and choose **Log In** for each agent. Orchestra keeps a separate config folder for each
profile under `~/.orchestra/profiles/` (through the CLI's config-folder variables), so
a profile starts without your usual CLI settings, MCP servers and skills; Settings →
Profiles offers to install the Orchestra Skill when a profile is missing it. A workspace
chooses the profile its new sessions use, and the New Session dialog can choose another.

The Orchestra Skill lets agents in different sessions talk to each other: they send
requests and share the workspace Scratchpad through the `orchestra` CLI. Install it from
Settings → Agents → Orchestra Skill, or run:

```sh
npx skills add https://github.com/theorchestradev/orchestra --skill orchestra -g
```

## Build from source

Requires Go, Node.js and the [Wails CLI](https://wails.io) v2.16.0 or later
(`go install github.com/wailsapp/wails/v2/cmd/wails@v2.16.0`), plus the Xcode command
line tools on macOS or these packages on Ubuntu:

```sh
sudo apt install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
```

```sh
npm --prefix frontend ci
wails dev                # on Linux: wails dev -tags webkit2_41
make build               # build/bin/Orchestra.app, or build/bin/orchestra on Linux
make demo                # build and open an isolated demo of this worktree
make demo DEMO_LAUNCH=0   # build and package the demo without opening it
```

`make demo` also requires Python 3. It builds the current worktree, including uncommitted changes, with development
build information and no release telemetry or updater. On macOS it creates
`build/bin/demo/Orchestra Demo - <worktree>.app` with its own bundle identifier;
on Linux it creates `build/bin/demo/orchestra-demo`. Open that bundle or launcher
to reopen the demo: its launcher always selects the isolated environment.

Each worktree keeps its own demo state under `/tmp/orchestra-demo-<uid>-<worktree-hash>`.
Preferences, themes, logs, session hosts, CLI configuration, caches and sample Git
repositories stay there. Rebuilding preserves that state; the operating system may
clear it with other temporary files. Run `python3 scripts/DemoSmoke.py` to verify the
launcher isolation and fixture persistence. Quit the demo and stop its background sessions
before rebuilding. To start fresh, remove **only the printed demo data directory**
after closing the demo.

The demo uses the real app and native bridge with simulated agent CLIs, GitHub data
and skill installs. It starts with a clean environment and a separate home directory;
it does not copy your workspaces, settings, themes or credentials. Subscription usage
and model queries may show unavailable because no account is connected. This is data
isolation, not an OS sandbox: opening real folders or external applications still
accesses those resources. Use the sample repositories for disposable validation.

Pushing a SemVer tag such as `v0.2.0` runs
[the release workflow](.github/workflows/release.yml), which publishes signed builds.

## Contributors

<a href="https://github.com/theorchestradev/orchestra/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=theorchestradev/orchestra" />
</a>

Made with [contrib.rocks](https://contrib.rocks).

## Contributing

Read [AGENTS.md](AGENTS.md) for the conventions and the checks to run before opening a
pull request. Tests never send prompts to agent services or touch your agent settings.

## Privacy

Usage sharing is off until you opt in. [Privacy & usage data](docs/privacy.md) lists
every event and how to disable it.

## License

[MIT](LICENSE)

### Manage sessions from the CLI

From an Orchestra terminal session, create, rename or close a session:

```sh
orchestra session create --agent codex --model gpt-6.1-sol --name "Review" --prompt "Review the repository"
orchestra session rename SESSION_ID --name "Code review" [--workspace ID_OR_NAME]
orchestra session close SESSION_ID [--workspace ID_OR_NAME]
```

`--workspace ID_OR_NAME` selects another workspace by ID or exact, case-sensitive
name. Ambiguous names require an ID; unknown workspaces fail. This option applies
to session creation, renaming and closing; inbox, requests, session list and Scratchpad keep their original scope.
`session close` stops the process and removes the session, preserving its worktree.
Without `--repository`, the same workspace inherits the calling session's repository;
another workspace uses the last New Session repository, or the first available.

`--model` and `--effort` choose how the agent launches, and `--prompt-file PATH` or
`--stdin` can supply the prompt instead. `--repository ID` chooses another repository in
that workspace, and `--worktree`, with optional `--branch` and `--base`, gives the
session its own branch and folder. A repeated `--request-id` returns the same session.
The command returns session JSON and saves the prompt without starting an agent. Open the
session to start it, or turn on **Let Agents Start Sessions** in Settings so `--start` can
start it, with up to 5 such sessions running per workspace. Automations use the same Store session creation flow
and start the scheduled session through TerminalSession while the app is open.

### Manage automations from the CLI

From an Orchestra terminal session with the app open:

```sh
orchestra automation create --name "Monday review" --agent codex --prompt "Review this repository" --days mon --time 09:00 --timezone America/Sao_Paulo
orchestra automation list
orchestra automation show AUTOMATION_ID
orchestra automation update AUTOMATION_ID --prompt-file ./review.txt --model gpt-6.1-sol
orchestra automation enable AUTOMATION_ID
orchestra automation disable AUTOMATION_ID
orchestra automation run AUTOMATION_ID
orchestra automation delete AUTOMATION_ID
```

Automations are global and shared with the app UI. Creation is **disabled by default**;
add `--enabled` only when scheduling is requested. Agents should create, activate or
run automations only at the user's request. All commands return JSON through the
existing authenticated app connection; the CLI never launches an agent directly.

Creation inherits the calling session's workspace and repository. `--workspace ID_OR_NAME`
selects a workspace by ID or exact, unambiguous name; a different workspace uses its
default repository. `--repository ID` selects a repository in that workspace.
`list` returns all automations, optionally filtered by `--workspace`. Other commands
target stable automation IDs globally. Updates preserve omitted fields, including
model/effort, and can change the repository within the saved workspace.

Schedules use `--time HH:MM` with `--days daily` or comma-separated weekdays
(`sun,mon,tue,wed,thu,fri,sat`). One-time schedules use `--date YYYY-MM-DD`;
when updating a recurring automation, also pass `--days once`. The timezone defaults
to **UTC**; use `--timezone` with an IANA name to select another zone. Invalid zones,
times and dates are rejected. Enabling a one-time schedule requires a future time.
Prompts accept exactly one of `--prompt TEXT`, `--prompt-file PATH` or `--stdin`.
`update` also accepts `--enabled` or `--disabled`. `run` executes once through the
app's normal automation path without changing its enabled state or next scheduled run.
The app owns scheduling, persistence and session processes; it must remain open.
