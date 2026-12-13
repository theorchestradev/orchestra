# Windows support

Orchestra builds, runs sessions and updates itself on Windows. Releases publish
`Orchestra-<version>-windows-x86_64.zip`, and `.github/workflows/windows.yml` builds and
tests every change on Windows. Issue
[#66](https://github.com/theorchestradev/orchestra/issues/66) tracks the port; what still
needs a real Windows machine is listed under [Not verified yet](#not-verified-yet).

## Baseline

| | Supported |
| --- | --- |
| Windows version | Windows 10 version 1803 or later, and Windows 11. `AF_UNIX` sockets, which the CLI and the session host use, arrived in 1803; ConPTY arrived in 1809. |
| Architecture | x64 (`windows/amd64`). ARM64 is a separate follow-up; nothing in the code prevents it. |
| WebView2 | The Evergreen runtime, which Windows 11 and updated Windows 10 include. Wails offers the Microsoft installer when an app starts without it. |
| Git for Windows | Required. Sessions, model lists and the Skill install run their launch script through its Git Bash (`<Git>\bin\bash.exe`, found from `git.exe` on `PATH`, `Program Files` or `CLAUDE_CODE_GIT_BASH_PATH`), the same prerequisite Claude Code has on Windows. The scripts and agent commands are POSIX, so they run unchanged. `System32\bash.exe`, which starts WSL, is never used. Without Git Bash, starting a session fails with an error that links the installer. |
| Terminal shell | A plain terminal session opens PowerShell 7 (`pwsh.exe`) when installed, otherwise Windows PowerShell, otherwise `COMSPEC`. `SHELL` is ignored on Windows because it usually names an MSYS or WSL path. |
| WSL | Never required. WSL integration is tracked separately. |
| State | `%USERPROFILE%\.orchestra\`, the same `~/.orchestra/` convention as macOS and Linux. Moving it needs an explicit migration like `MigrateState`. |
| Local IPC | Unix domain sockets in the runtime folder, as on macOS and Linux. The folder lives under the user's profile, whose ACL keeps other users out. Named pipes were considered and rejected for now: they would add a second transport and a second identity model for no gain on 1803 and later. |

## How it works

- **Sessions** run in a ConPTY (`internal/conpty`) inside a job object with
  `KILL_ON_JOB_CLOSE`. Stopping a session ends its whole process tree at once, since
  Windows has no SIGTERM a console program reliably receives; the app or the host exiting
  ends whatever its sessions left behind. Ctrl+C reaches the session as console input.
- **Keep Sessions Running After Quitting** uses the same session host as macOS and Linux.
  The host runs the ConPTY sessions, starts detached and outside the app's job, and owns
  the jobs, so its sessions outlive the app and end with the host.
- **The `orchestra` CLI** is in the runtime folder twice: an `orchestra` sh shim for Git
  Bash and an `orchestra.cmd` shim for PowerShell and `cmd`.
- **Linear and OpenRouter keys and the Jira connection** live in Windows Credential Manager, encrypted with the
  user's login. Nothing is written in plaintext.
- **Updates** download `Orchestra-<version>-windows-x86_64.zip`, check it against
  `SHA256SUMS`, unpack `orchestra.exe` beside the running one and check its `--version`.
  Quitting renames the running executable aside (Windows allows renaming, not deleting, a
  running executable) and moves the new one into place, putting the old one back if that
  fails. A hidden PowerShell waits for the app to exit and opens the new version. The
  renamed executable is deleted at the next start. Updating needs write access to the
  folder that holds `orchestra.exe`.
- **Distribution** is a portable zip; unzip it into a folder you can write to, such as
  `%LOCALAPPDATA%\Programs\Orchestra`. Removing that folder uninstalls it; state stays in
  `%USERPROFILE%\.orchestra\` until removed by hand. The build is not code-signed yet, so
  SmartScreen may warn the first time it opens. Signing (for example Azure Trusted
  Signing) is the follow-up before advertising production support.

## Still unavailable

| Feature | Behavior on Windows | Follow-up |
| --- | --- | --- |
| Open in… apps | Editors found on `PATH` (`code`, `cursor`, …) and File Explorer. No icons. | Registry or Start Menu discovery and Windows terminals. |
| Monospace fonts | The font list is empty, because it comes from `fc-list`. | Enumerate fonts with DirectWrite or the registry. |
| Stopping helper processes | `killProcessGroup` ends only a helper such as a model list, not its children. | Reuse a job object for helpers. |
| Native menu | None, as on Linux; the page handles shortcuts with Ctrl. | Verify shortcuts and focus in a real window. |
| Code signing | Unsigned; SmartScreen warns. | Choose a signing service and sign in `release.yml`. |
| Installer | Portable zip only; no Start Menu entry. | An MSIX or Inno Setup installer, or a winget manifest. |

## Not verified yet

CI runs the ConPTY, session host, update unpack and executable swap tests on
`windows-2022`, but these need a real Windows window and real agents:

- Dialogs, themes, small windows, keyboard navigation and focus.
- Each agent's Ctrl+C behavior and its status hooks, which run where each agent runs its
  hooks; an agent that uses `cmd` or PowerShell instead of Git Bash may not report status.
- Git worktrees, Changes and Files with spaces, non-ASCII paths and other drives. Windows
  volumes are usually case-insensitive, so two repositories whose paths differ only by
  case would collide; this is not handled yet.
- An update from one published release to the next, and its relaunch.

## Verifying

Windows CI runs the frontend tests and build, `go vet`, `go test -race` and
`make build`. `.gitattributes` keeps every checkout at LF, which Prettier and the tests
that read source and documentation files expect. Most `internal/core` tests carry
`//go:build !windows`: they start fake agents as `sh` scripts, make symlinks, use `/tmp`
or check POSIX permission bits. Windows has its own tests in `*_windows_test.go`. Local
builds need Go, Node, GNU make and the Wails CLI. There is no Windows visual fixture yet.
