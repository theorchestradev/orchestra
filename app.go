package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/theorchestradev/orchestra/internal/appearance"
	"github.com/theorchestradev/orchestra/internal/apps"
	"github.com/theorchestradev/orchestra/internal/core"
	"github.com/theorchestradev/orchestra/internal/deckpdf"
	"github.com/theorchestradev/orchestra/internal/deckpptx"
	"github.com/theorchestradev/orchestra/internal/telemetry"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type App struct {
	ctx               context.Context
	log               *slog.Logger
	store             *core.Store
	updater           *core.Updater
	telemetry         *telemetry.Client
	telemetryMu       sync.Mutex
	startupError      error
	frontendReady     atomic.Bool
	quitConfirmed     atomic.Bool
	usageMu           sync.Mutex
	usageCache        map[string]usageReading // By profile ID; "" is Default.
	openRouterMu      sync.Mutex
	openRouterCache   core.OpenRouterAccount
	openRouterChecked time.Time
	bot               *core.Bot
}

// statePath returns the workspace file, which ORCHESTRA_STATE_FILE overrides for QA.
func statePath() string {
	if path := os.Getenv("ORCHESTRA_STATE_FILE"); path != "" {
		return path
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".orchestra", "state.json")
}
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	path := statePath()
	if os.Getenv("ORCHESTRA_STATE_FILE") == "" {
		home, _ := os.UserHomeDir()
		from := filepath.Join(home, "Library", "Application Support", "Orchestra Rewrite")
		_, existed := os.Stat(path)
		// Earlier versions kept the workspace here. A custom state file never migrates.
		if a.startupError = core.MigrateState(from, filepath.Dir(path)); a.startupError != nil {
			a.log.Error("workspace migration failed", "error", a.startupError)
			return
		}
		if _, err := os.Stat(path); err == nil && existed != nil {
			a.log.Info("workspace migrated", "from", from)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		a.startupError = err
		return
	}
	a.store, a.startupError = core.OpenStore(path, exe, func(event string, data any) { runtime.EventsEmit(ctx, event, data) }, a.log, true)
	if a.startupError != nil {
		a.log.Error("workspace open failed", "error", a.startupError)
	}
	if a.store != nil {
		store := a.store
		store.LinearClient = a.linearClient
		store.JiraClient = a.jiraClient
		a.updater = core.NewUpdater(core.UpdaterOptions{
			Current:     version,
			Executable:  exe,
			Source:      core.GitHubReleases,
			Download:    core.GitHubDownload,
			Preferences: func() core.Preferences { return store.Snapshot().Preferences },
			Emit:        func(s core.UpdateStatus) { runtime.EventsEmit(ctx, "update", s) },
			Log:         a.log,
		})
		go a.updater.Run(ctx)
		go store.RunAutomations(ctx)
		emit := func(event string, data any) {
			if state, ok := data.(core.BotState); ok && event == "bot" {
				dockBadge(state)
			}
			runtime.EventsEmit(ctx, event, data)
		}
		if a.bot, err = core.OpenBot(ctx, filepath.Join(filepath.Dir(path), "bot.json"), emit); err != nil {
			a.log.Error("bot open failed", "error", err)
		} else {
			dockBadge(a.bot.Snapshot())
		}
		a.startBrowsers()
	}
	// A custom state file keeps worktrees beside it so QA runs stay isolated.
	if a.store != nil && os.Getenv("ORCHESTRA_STATE_FILE") == "" {
		home, _ := os.UserHomeDir()
		a.store.SetWorktreesDir(filepath.Join(home, ".orchestra", "worktrees"))
	}
	if a.store != nil {
		a.telemetry = telemetry.New(buildTelemetryKey, buildTelemetryHost, version, a.log)
		p := a.store.Snapshot().Preferences
		a.telemetry.SetConsent(p.TelemetryEnabled, p.TelemetryInstallID)
		a.store.SetTracker(a.telemetry.Track)
		a.trackAppOpened(p)
	}
}
func (a *App) shutdown(context.Context) {
	if a.bot != nil {
		a.bot.Close()
	}
	if a.store != nil {
		a.store.Shutdown()
	}
	// Sessions have stopped, so a staged update can replace the app now. The event is
	// tracked before telemetry flushes and only with the user's consent.
	if a.updater != nil {
		installed, err := a.updater.ApplyStaged()
		if err != nil {
			a.log.Error("update install failed", "error", err)
		}
		if installed != "" && a.telemetry != nil {
			a.telemetry.Track("update_installed", map[string]any{"from_version": version, "to_version": installed})
		}
	}
	if a.telemetry != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		a.telemetry.Close(ctx)
	}
}

func (a *App) TelemetryStatus() telemetry.Status {
	if a.telemetry == nil {
		return telemetry.Status{Reason: "Orchestra is starting."}
	}
	return a.telemetry.Status()
}

// Track is the only frontend analytics entry point and uses the same validator as Store.
func (a *App) Track(event string, props map[string]any) {
	if a.telemetry != nil {
		a.telemetry.Track(event, props)
	}
}
func (a *App) trackAppOpened(p core.Preferences) {
	kind := "built-in"
	if strings.HasPrefix(p.Theme, "custom:") {
		kind = "custom"
	}
	arch := goruntime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		arch = "other"
	}
	a.Track("app_opened", map[string]any{"version": version, "os": goruntime.GOOS, "arch": arch, "theme_kind": kind, "arc_mode": p.ArcMode})
}
func (a *App) SetTelemetryConsent(enabled bool) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	a.telemetryMu.Lock()
	defer a.telemetryMu.Unlock()
	if enabled && (a.telemetry == nil || !a.telemetry.Status().Available) {
		return core.State{}, fmt.Errorf("Usage sharing is unavailable in this environment.")
	}
	// Revoke before persistence: a failed disk write must not allow another send.
	if !enabled && a.telemetry != nil {
		a.telemetry.SetConsent(false, "")
	}
	previous := a.store.Snapshot().Preferences.TelemetryEnabled
	state, err := a.store.SetTelemetryConsent(enabled)
	if err == nil && a.telemetry != nil {
		a.telemetry.SetConsent(enabled, state.Preferences.TelemetryInstallID)
		if enabled && !previous {
			a.trackAppOpened(state.Preferences)
		}
	}
	return state, err
}
func (a *App) ready() error {
	if a.startupError != nil {
		return a.startupError
	}
	if a.store == nil {
		return fmt.Errorf("Orchestra is starting.")
	}
	return nil
}
func (a *App) State() (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.Snapshot(), nil
}
func (a *App) ChooseFolder() (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}

	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Repository Folder", CanCreateDirectories: false})
}

// ChooseFiles picks files to attach to a chat message. The agent reads them from their paths.
func (a *App) ChooseFiles() ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "Attach Files"})
}

// SavePastedImage saves an image pasted into a chat message and returns the path to attach.
// The image arrives as base64, which the bridge carries as a plain string.
func (a *App) SavePastedImage(id, data string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	image, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", errors.New("The clipboard image could not be read.")
	}
	return a.store.SavePastedImage(id, image)
}

// AttachmentPreview returns an attached image as a data URL for its thumbnail.
func (a *App) AttachmentPreview(path string) (string, error) {
	return core.AttachmentPreview(path)
}

// OpenAttachment opens a file attached to a message with its default app. Folders and
// programs are revealed in the file manager instead.
func (a *App) OpenAttachment(path string) error {
	reveal, err := core.AttachmentTarget(path)
	if err != nil {
		return err
	}
	return apps.OpenFile(path, reveal)
}

type usageReading struct {
	usage   []core.AgentUsage
	checked time.Time
}

// AgentUsage reads the Codex and Claude limits of a profile's accounts; "" is Default.
func (a *App) AgentUsage(refresh bool, profileID string) ([]core.AgentUsage, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	profile, err := a.store.Profile(profileID)
	if err != nil {
		return nil, err
	}
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	if a.usageCache == nil {
		a.usageCache = map[string]usageReading{}
	}
	cached, ok := a.usageCache[profileID]
	if !ok || time.Since(cached.checked) >= 5*time.Minute || (refresh && time.Since(cached.checked) >= 15*time.Second) {
		cached = usageReading{core.ReadAgentUsage(a.ctx, profile), time.Now()}
		a.usageCache[profileID] = cached
	}
	return cached.usage, nil
}

// QA workspaces use a separate Keychain service instead of the user's key.
func openRouterKeyService() string {
	service := "com.orchestra.openrouter"
	if path := os.Getenv("ORCHESTRA_STATE_FILE"); path != "" {
		service += fmt.Sprintf(".workspace-%x", sha256.Sum256([]byte(path)))
	}
	return service
}
func (a *App) OpenRouterUsage(refresh bool) (core.OpenRouterAccount, error) {
	if err := a.ready(); err != nil {
		return core.OpenRouterAccount{}, err
	}
	a.openRouterMu.Lock()
	defer a.openRouterMu.Unlock()
	if !a.openRouterChecked.IsZero() && time.Since(a.openRouterChecked) < 5*time.Minute && (!refresh || time.Since(a.openRouterChecked) < 15*time.Second) {
		return a.openRouterCache, nil
	}
	key, err := core.OpenRouterKey(openRouterKeyService())
	if err != nil {
		return core.OpenRouterAccount{}, err
	}
	result := core.OpenRouterAccount{}
	if key != "" {
		result, err = core.ReadOpenRouterUsage(a.ctx, key)
		if err != nil {
			result.Message = err.Error()
		}
	}
	a.openRouterCache, a.openRouterChecked = result, time.Now()
	return result, nil
}
func (a *App) SetOpenRouterKey(key string) (core.OpenRouterAccount, error) {
	if err := a.ready(); err != nil {
		return core.OpenRouterAccount{}, err
	}
	a.openRouterMu.Lock()
	defer a.openRouterMu.Unlock()
	key = strings.TrimSpace(key)
	result, err := core.ReadOpenRouterUsage(a.ctx, key)
	if err != nil {
		return core.OpenRouterAccount{}, err
	}
	if err := core.SaveOpenRouterKey(openRouterKeyService(), key); err != nil {
		return core.OpenRouterAccount{}, err
	}
	a.openRouterCache, a.openRouterChecked = result, time.Now()
	return result, nil
}
func (a *App) RemoveOpenRouterKey() error {
	if err := a.ready(); err != nil {
		return err
	}
	a.openRouterMu.Lock()
	defer a.openRouterMu.Unlock()
	if err := core.RemoveOpenRouterKey(openRouterKeyService()); err != nil {
		return err
	}
	a.openRouterCache, a.openRouterChecked = core.OpenRouterAccount{}, time.Time{}
	return nil
}
func (a *App) CreateWorkspace(name, directory, description string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}

	state, err := a.store.CreateWorkspace(name, directory, description)
	if err == nil {
		if detected, e := a.store.DetectRepository(state.SelectedWorkspaceID); e == nil {
			state = detected
		}
		for _, p := range state.Workspaces {
			if p.ID == state.SelectedWorkspaceID {
				a.Track("project_added", map[string]any{"has_github_repository": p.Repositories[0].GitHub != ""})
				break
			}
		}
	}
	return state, err
}

// AddRepository and RemoveRepository manage a workspace's repositories.
// Removing one never touches its folder.
func (a *App) AddRepository(workspace, directory string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.AddRepository(workspace, directory)
}
func (a *App) RemoveRepository(workspace, repository string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.RemoveRepository(workspace, repository)
}
func (a *App) RemoveWorkspace(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	state, err := a.store.RemoveWorkspace(id)
	a.pruneBrowsers()
	return state, err
}
func (a *App) Rename(id, name string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.Rename(id, name)
}
func (a *App) EditWorkspace(id, name, description, emoji string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.EditWorkspace(id, name, description, emoji)
}
func (a *App) Select(workspace, destination string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}

	return a.store.Select(workspace, destination)
}
func (a *App) ToggleWorkspace(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.ToggleWorkspace(id)
}
func (a *App) MoveWorkspace(id string, index int) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.MoveWorkspace(id, index)
}
func (a *App) MoveSession(id string, index int) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.MoveSession(id, index)
}
func (a *App) CreateSessionFolder(workspaceID, name string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CreateSessionFolder(workspaceID, name)
}
func (a *App) RenameSessionFolder(id, name string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.RenameSessionFolder(id, name)
}
func (a *App) ToggleSessionFolder(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.ToggleSessionFolder(id)
}
func (a *App) SetSessionFolder(sessionID, folderID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetSessionFolder(sessionID, folderID)
}
func (a *App) DeleteSessionFolder(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.DeleteSessionFolder(id)
}
func (a *App) SetSidebarOrder(workspaceID string, ids []string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetSidebarOrder(workspaceID, ids)
}
func (a *App) MoveScratchpad(workspaceID string, index int) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.MoveScratchpad(workspaceID, index)
}
func (a *App) SaveScratchpad(id, text string, revision int) (int, error) {
	return a.store.SaveScratchpad(id, text, revision)
}
func (a *App) RenameScratchpad(id, name string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.RenameScratchpad(id, name)
}
func (a *App) SetScratchpadMode(id, mode string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetScratchpadMode(id, mode)
}
func (a *App) DeleteScratchpad(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.DeleteScratchpad(id)
}
func (a *App) SetPreferences(p core.Preferences) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	state, err := a.store.SetPreferences(p)
	if err == nil {
		a.applyAppearance(state.Preferences.Appearance)
		appearance.SetAppIcon(appIcon(state.Preferences.AppIcon))
	}
	return state, err
}
func (a *App) CreateSession(workspace, repository, agent, name, prompt string, createWorktree bool, workItem *core.WorkItemReference, model, effort, profileID, branch, base, interfaceMode string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}

	state, err := a.store.CreateSession(workspace, repository, agent, name, prompt, createWorktree, workItem, model, effort, profileID, branch, base, interfaceMode)
	if err == nil && workItem != nil && workItem.Provider == "github" {
		action := "work_on"
		if workItem.Review {
			action = "review"
		}
		a.Track("github_action", map[string]any{"action": action})
	}
	return state, err
}

// RemoteOptions lists the ~/.ssh/config hosts and the agents New Session offers for remote sessions.
func (a *App) RemoteOptions() (core.RemoteOptions, error) {
	if err := a.ready(); err != nil {
		return core.RemoteOptions{}, err
	}
	return a.store.RemoteOptions(), nil
}

// CreateRemoteSession adds a session that runs on an SSH host in a folder there.
func (a *App) CreateRemoteSession(workspace, repository, agent, name, host, directory, model, effort string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CreateRemoteSession(workspace, repository, agent, name, host, directory, model, effort)
}

// CanCreateWorktree reports whether new sessions in the repository can start in a worktree.
func (a *App) CanCreateWorktree(workspace, repository string) (bool, error) {
	if err := a.ready(); err != nil {
		return false, err
	}
	return a.store.CanCreateWorktree(workspace, repository)
}

// WorktreeBranches lists the branches a new session worktree can start from.
func (a *App) WorktreeBranches(workspace, repository string) (core.WorktreeBranches, error) {
	if err := a.ready(); err != nil {
		return core.WorktreeBranches{}, err
	}
	return a.store.WorktreeBranches(workspace, repository)
}

// PreviewBranchNaming shows Branch Naming's examples for a format being edited.
func (a *App) PreviewBranchNaming(naming core.BranchNaming) core.BranchNamingPreview {
	return core.PreviewBranchNaming(naming)
}

// NewSessionBranch previews the branch and worktree folder a new session would get.
func (a *App) NewSessionBranch(workspace, repository, agent, name string, workItem *core.WorkItemReference, branch string) (core.NewBranch, error) {
	if err := a.ready(); err != nil {
		return core.NewBranch{}, err
	}
	return a.store.NewSessionBranch(workspace, repository, agent, name, workItem, branch)
}

// KeepLocalMainUpToDate and DismissLocalMainNotice back the notice shown when a new session
// worktree finds local main behind origin.
func (a *App) KeepLocalMainUpToDate(workspaceID, repositoryID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.KeepLocalMainUpToDate(workspaceID, repositoryID)
}
func (a *App) DismissLocalMainNotice(workspaceID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.DismissLocalMainNotice(workspaceID)
}

func (a *App) AgentLaunchOptions(agent, profileID string) (core.AgentLaunchOptions, error) {
	if err := a.ready(); err != nil {
		return core.AgentLaunchOptions{}, err
	}
	profile, err := a.store.Profile(profileID)
	if err != nil {
		return core.AgentLaunchOptions{}, err
	}
	return core.LaunchOptions(a.ctx, agent, profile)
}

// AgentModels lists the models and efforts Work on and Review can start an agent with.
func (a *App) AgentModels(agent string) ([]core.AgentModel, error) {
	return core.AgentModels(a.ctx, agent)
}

// AgentSkillStatus, AgentSkillCommand and InstallAgentSkill back Settings → Agents →
// Agent Skill. Installing runs only when the user clicks Install or Update.
func (a *App) AgentSkillStatus() core.SkillStatus { return core.AgentSkillStatus(a.ctx) }
func (a *App) AgentSkillCommand(agents []string) (string, error) {
	return core.SkillCommand(agents)
}
func (a *App) InstallAgentSkill(agents []string) (core.SkillInstall, error) {
	if err := a.ready(); err != nil {
		return core.SkillInstall{}, err
	}
	return core.InstallAgentSkill(a.ctx, agents, a.store.Profiles())
}

// InstallProfileSkill installs the Orchestra skill where a profile is missing it; "" is Default.
// It runs only when the user clicks Install in Settings → Profiles.
func (a *App) InstallProfileSkill(profileID string) (core.SkillInstall, error) {
	if err := a.ready(); err != nil {
		return core.SkillInstall{}, err
	}
	profile, err := a.store.Profile(profileID)
	if err != nil {
		return core.SkillInstall{}, err
	}
	return core.InstallProfileSkill(a.ctx, profile)
}

// CreateProfile, EditProfile and RemoveProfile back Settings → Profiles.
func (a *App) CreateProfile(name, emoji string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CreateProfile(name, emoji)
}
func (a *App) EditProfile(id, name, emoji string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.EditProfile(id, name, emoji)
}
func (a *App) RemoveProfile(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	state, err := a.store.RemoveProfile(id)
	if err == nil {
		a.forgetUsage(id)
	}
	return state, err
}
func (a *App) forgetUsage(profileID string) {
	a.usageMu.Lock()
	defer a.usageMu.Unlock()
	delete(a.usageCache, profileID)
}
func (a *App) SetWorkspaceProfile(workspace, profileID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetWorkspaceProfile(workspace, profileID)
}
func (a *App) SetWorkspaceAgent(workspace, agent string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetWorkspaceAgent(workspace, agent)
}
func (a *App) SetWorkspaceBranchNaming(workspace string, naming *core.BranchNaming) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetWorkspaceBranchNaming(workspace, naming)
}
func (a *App) ShowWorkspaceSource(workspace, source string, shown bool) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.ShowWorkspaceSource(workspace, source, shown)
}

// ProfileLogins asks each agent's CLI whether the profile is signed in; "" is Default.
func (a *App) ProfileLogins(profileID string) ([]core.ProfileLogin, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	profile, err := a.store.Profile(profileID)
	if err != nil {
		return nil, err
	}
	return core.ProfileLogins(a.ctx, profile), nil
}

// LogIn adds a terminal session in the workspace that runs the agent's login command with the
// profile's config folder. The user completes the sign-in there.
func (a *App) LogIn(workspace, profileID, agent string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	a.forgetUsage(profileID)
	return a.store.LogIn(workspace, profileID, agent)
}

func (a *App) CloseSession(id string, removeWorktree bool) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CloseSession(id, removeWorktree)
}
func (a *App) StartSession(id string, newConversation bool, cols, rows int) (core.TerminalOutput, error) {
	if err := a.ready(); err != nil {
		return core.TerminalOutput{}, err
	}

	output, err := a.store.StartSession(id, newConversation, cols, rows)
	if err != nil {
		a.Track("error_shown", map[string]any{"code": "session_start_failed"})
	}
	return output, err
}
func (a *App) ChatSnapshot(id string) (core.ChatSnapshot, error) {
	if err := a.ready(); err != nil {
		return core.ChatSnapshot{}, err
	}
	return a.store.ChatSnapshot(id)
}
func (a *App) SendChat(id, text string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.SendChat(id, text)
}
func (a *App) SetChatDraft(id string, hasDraft bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	a.store.SetChatDraft(id, hasDraft)
	return nil
}
func (a *App) InterruptChat(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.InterruptChat(id)
}
func (a *App) RespondChat(id, messageID, value string, allow, cancelled bool) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.RespondChat(id, messageID, value, allow, cancelled)
}

// AllowChatForSession allows a chat permission request and its tool for the rest of the chat.
func (a *App) AllowChatForSession(id, messageID string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.AllowChatForSession(id, messageID)
}
func (a *App) SetSessionMode(id, mode string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetSessionMode(id, mode)
}
func (a *App) SetSessionModel(id, model, effort string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SetSessionModel(id, model, effort)
}
func (a *App) StopSession(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.StopSession(id)
}
func (a *App) TerminalSnapshot(id string) (core.TerminalOutput, error) {
	if err := a.ready(); err != nil {
		return core.TerminalOutput{}, err
	}

	return a.store.TerminalSnapshot(id)
}
func (a *App) WriteTerminal(id, text string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.WriteTerminal(id, text)
}
func (a *App) ResizeTerminal(id string, cols, rows int) error {
	if err := a.ready(); err != nil {
		return err
	}

	return a.store.ResizeTerminal(id, cols, rows)
}
func (a *App) InitializeGitRepository(workspace, repository string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.InitializeGitRepository(workspace, repository)
}
func (a *App) DetectRepository(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.DetectRepository(id)
}

// The work item methods act on one source of a workspace's Work Items or Reviews.
func (a *App) WorkItems(workspace, source, state string) ([]core.WorkItem, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.WorkItems(workspace, source, state)
}
func (a *App) WorkItemDetail(workspace, source, id string) (core.WorkItemDetail, error) {
	if err := a.ready(); err != nil {
		return core.WorkItemDetail{}, err
	}
	return a.store.WorkItemDetail(workspace, source, id)
}
func (a *App) WorkItemOptions(workspace, source, field string) (any, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.WorkItemOptions(workspace, source, field)
}
func (a *App) UpdateWorkItem(workspace, source, id, field string, values []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	err := a.store.UpdateWorkItem(workspace, source, id, field, values)
	if err == nil && strings.HasPrefix(source, "github:") {
		a.Track("github_action", map[string]any{"action": "edit_metadata"})
	}
	return err
}
func (a *App) SendRequest(from, to, text string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}

	return a.store.SendRequest(from, to, text)
}
func (a *App) CancelRequest(id string) (core.State, error) { return a.store.CancelRequest(id) }
func (a *App) ExecuteRequest(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.ExecuteRequest(id)
}

func (a *App) SystemPalettes() map[string][]string { return appearance.SystemPalettes() }

// TerminalFonts lists the installed monospaced font families by name; it is empty when listing fails.
func (a *App) TerminalFonts() []string { return appearance.MonospaceFonts() }

// OpenInApps lists the installed editors, terminals and file manager that can open a session's folder.
func (a *App) OpenInApps() []apps.App { return apps.Installed() }

// OpenSessionIn opens a session's worktree, or its repository folder, in an installed app. The folder
// comes from the session, never from the caller.
func (a *App) OpenSessionIn(id, app string) error {
	if err := a.ready(); err != nil {
		return err
	}
	folder, err := a.store.SessionFolder(id)
	if err != nil {
		return err
	}
	return apps.Open(app, folder)
}

// AboutInfo returns the build details that macOS shows in its About panel. Platforms
// without that panel show them in Settings.
func (a *App) AboutInfo() string { return aboutMessage() }

// UpdateStatus returns the last update check; CheckForUpdates runs one now and reports
// its error, unlike the automatic checks.
func (a *App) UpdateStatus() (core.UpdateStatus, error) {
	if err := a.ready(); err != nil {
		return core.UpdateStatus{}, err
	}
	return a.updater.Status(), nil
}
func (a *App) CheckForUpdates() (core.UpdateStatus, error) {
	if err := a.ready(); err != nil {
		return core.UpdateStatus{}, err
	}
	return a.updater.Check(a.ctx, true), nil
}

// InstallUpdate downloads and verifies a release and stages it for quitting. The
// frontend then quits through the normal flow when the user chose to restart.
func (a *App) InstallUpdate(version string, restart bool) (core.UpdateStatus, error) {
	if err := a.ready(); err != nil {
		return core.UpdateStatus{}, err
	}
	return a.updater.Install(a.ctx, version, restart), nil
}
func (a *App) CancelUpdateInstall() {
	if a.updater != nil {
		a.updater.CancelInstall()
	}
}

// WindowTranslucency turns the window's vibrancy on or off and reports whether it is in effect,
// which it is not while macOS Reduce Transparency is on.
func (a *App) WindowTranslucency(on bool, opacity int) bool {
	return appearance.SetWindowTranslucent(on, opacity)
}

// themesDirectory is ~/.orchestra/themes. A custom state file uses Themes/ beside it instead,
// keeping QA runs isolated.
func themesDirectory() string {
	if file := os.Getenv("ORCHESTRA_STATE_FILE"); file != "" {
		return filepath.Join(filepath.Dir(file), "Themes")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".orchestra", "themes")
}

// CustomThemes reads the themes directory on every call, so edits apply when the picker opens.
func (a *App) CustomThemes() appearance.CustomThemes {
	return appearance.LoadCustomThemes(themesDirectory())
}

// DuplicateTheme saves the colors of the selected theme as a new custom theme.
func (a *App) DuplicateTheme(name string, light, dark, ansi []string) (appearance.CustomTheme, error) {
	return appearance.DuplicateTheme(themesDirectory(), name, light, dark, ansi)
}

// RevealCustomTheme shows a custom theme's folder in Finder or the file manager.
func (a *App) RevealCustomTheme(id string) error {
	folder, err := appearance.CustomThemeFolder(themesDirectory(), id)
	if err != nil {
		return err
	}
	return appearance.RevealTheme(folder)
}

func (a *App) beforeClose(context.Context) bool {
	if a.quitConfirmed.Load() || !a.frontendReady.Load() || a.ready() != nil {
		return false
	}
	runtime.EventsEmit(a.ctx, "quit-request", a.store.Snapshot())
	return true
}

// ConfirmQuit quits after the Quit dialog. stopSessions also stops the sessions that would
// keep running in the background.
func (a *App) ConfirmQuit(stopSessions bool) {
	if a.store != nil {
		a.store.StopSessionsOnQuit(stopSessions)
	}
	a.quitConfirmed.Store(true)
	runtime.Quit(a.ctx)
}
func (a *App) domReady(context.Context) {
	moveAppMenuItems()
	a.frontendReady.Store(true)
	if a.ready() != nil {
		return
	}
	p := a.store.Snapshot().Preferences
	a.applyAppearance(p.Appearance)
	appearance.SetAppIcon(appIcon(p.AppIcon))
}

// applyAppearance sets the native window chrome. With "system" the window follows the OS, and so
// does the webview's prefers-color-scheme.
func (a *App) applyAppearance(mode string) {
	switch mode {
	case "system":
		runtime.WindowSetSystemDefaultTheme(a.ctx)
	case "light":
		runtime.WindowSetLightTheme(a.ctx)
	default:
		runtime.WindowSetDarkTheme(a.ctx)
	}
	appearance.SetWindowAppearance(mode)
}

// SessionDiff reads what the session changed in its working folder. It only reads Git.
func (a *App) SessionDiff(id string) (core.SessionDiff, error) {
	if err := a.ready(); err != nil {
		return core.SessionDiff{}, err
	}
	return a.store.SessionDiff(id)
}

// SessionPullRequest reads the pull request and checks for the session's branch. It only
// reads Git and GitHub; activity adds the pull request's reviews and comments.
func (a *App) SessionPullRequest(id string, activity bool) (core.PullRequestStatus, error) {
	if err := a.ready(); err != nil {
		return core.PullRequestStatus{}, err
	}
	return a.store.SessionPullRequest(id, activity)
}

func (a *App) SelectSessionPullRequest(id string, number int) (core.PullRequestStatus, error) {
	if err := a.ready(); err != nil {
		return core.PullRequestStatus{}, err
	}
	return a.store.SelectSessionPullRequest(id, number)
}

// PullRequestCheckFailure describes a failed check as text the user can copy.
func (a *App) PullRequestCheckFailure(id string, jobID int64) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.store.PullRequestCheckFailure(id, jobID)
}

// ReviewStatus reads a review's checks for Reviews.
func (a *App) ReviewStatus(workspace, source, id string) (core.PullRequestStatus, error) {
	if err := a.ready(); err != nil {
		return core.PullRequestStatus{}, err
	}
	return a.store.ReviewStatus(workspace, source, id)
}

// ReviewCheckFailure describes a failed check of a review as text to copy.
func (a *App) ReviewCheckFailure(workspace, source string, jobID int64) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.store.ReviewCheckFailure(workspace, source, jobID)
}

// SessionFiles lists a folder or previews a text file inside the session folder.
func (a *App) SessionFiles(id, path string) (core.SessionFiles, error) {
	if err := a.ready(); err != nil {
		return core.SessionFiles{}, err
	}
	return a.store.SessionFiles(id, path)
}

// WorkspaceIcons maps workspace IDs to the favicon or app icon found in their first repository's
// folder, as data URLs. Workspaces without one are left out.
func (a *App) WorkspaceIcons() map[string]string {
	result := map[string]string{}
	if a.ready() != nil {
		return result
	}
	for _, p := range a.store.Snapshot().Workspaces {
		if icon := core.WorkspaceIcon(p.Repositories[0].Directory); icon != "" {
			result[p.ID] = icon
		}
	}
	return result
}

func (a *App) SaveAutomation(automation core.Automation) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.SaveAutomation(automation)
}
func (a *App) DeleteAutomation(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.DeleteAutomation(id)
}

func (a *App) ClearAutomationHistory(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.ClearAutomationHistory(id)
}

func (a *App) RunAutomation(id string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.RunAutomation(id)
}

// SessionComparison selects the branch comparison or the original worktree baseline.
func (a *App) SessionComparison(id string, sinceStart bool) (core.SessionDiff, error) {
	if err := a.ready(); err != nil {
		return core.SessionDiff{}, err
	}
	return a.store.SessionComparison(id, sinceStart)
}
func (a *App) SessionBranch(id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	return a.store.SessionBranch(id)
}

func (a *App) readyBot() error {
	if err := a.ready(); err != nil {
		return err
	}
	if a.bot == nil {
		return fmt.Errorf("The bot could not start. Check %s.", filepath.Join(filepath.Dir(statePath()), "bot.json"))
	}
	return nil
}
func (a *App) BotState() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.Snapshot(), nil
}
func (a *App) BotMessagesBefore(id string) ([]core.BotMessage, error) {
	if err := a.readyBot(); err != nil {
		return nil, err
	}
	return a.bot.MessagesBefore(id), nil
}
func (a *App) SendBotMessage(text string, images []string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SendWithImages(text, images)
}

// ChooseBotImages picks images to attach to a message for the bot, which sees them itself.
func (a *App) ChooseBotImages() ([]string, error) {
	if err := a.readyBot(); err != nil {
		return nil, err
	}
	return runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{
		Title:   "Attach Images",
		Filters: []runtime.FileFilter{{DisplayName: "Images", Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp"}},
	})
}

// SaveBotImage keeps an image pasted into the bot's composer and returns the path to attach.
func (a *App) SaveBotImage(data string) (string, error) {
	if err := a.readyBot(); err != nil {
		return "", err
	}
	image, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", errors.New("The clipboard image could not be read.")
	}
	return a.bot.SaveImage(image)
}

// SendBotMessageNow stops the reply in progress and sends text with images, or the queued message id.
func (a *App) SendBotMessageNow(id, text string, images []string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SendNow(id, text, images...)
}
func (a *App) UpdateBotQueued(id, text string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.UpdateQueued(id, text)
}

// RemoveBotQueued removes one queued message, or all of them when id is "".
func (a *App) RemoveBotQueued(id string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.RemoveQueued(id)
}
func (a *App) StopBotReply() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	a.bot.Stop()
	return a.bot.Snapshot(), nil
}
func (a *App) SetBotPaused(paused bool) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetPaused(paused)
}
func (a *App) SetBotDebug(debug bool) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetDebug(debug)
}
func (a *App) SetBotProvider(provider string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetProvider(provider)
}
func (a *App) SetBotModel(model string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetModel(model)
}
func (a *App) SetBotProfile(profile core.BotProfile) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetProfile(profile)
}
func (a *App) SetBotMascot(mascot string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetMascot(mascot)
}
func (a *App) BotConnectors() ([]core.BotConnector, error) {
	if err := a.readyBot(); err != nil {
		return nil, err
	}
	return a.bot.ListConnectors(a.ctx)
}
func (a *App) SetBotConnectors(names []string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetConnectors(names)
}
func (a *App) SetBotRoutinePaused(id string, paused bool) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetRoutinePaused(id, paused)
}
func (a *App) UpdateBotRoutine(id, title, prompt string, every int) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.UpdateRoutine(id, title, prompt, every)
}

// AnswerBotApproval allows or denies a connector call the bot is waiting on.
func (a *App) AnswerBotApproval(id string, allow bool) error {
	if err := a.readyBot(); err != nil {
		return err
	}
	return a.bot.AnswerApproval(id, allow)
}
func (a *App) CancelBotRoutine(id string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.CancelRoutine(id)
}

// SetBotMemory adds a memory when id is "", or changes one.
func (a *App) SetBotMemory(id, text string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.SetMemory(id, text)
}
func (a *App) ForgetBotMemory(id string) (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.ForgetMemory(id)
}

// BotJournal returns a page of the bot's journal before day, or its latest days.
func (a *App) BotJournal(before string) ([]core.BotJournalDay, error) {
	if err := a.readyBot(); err != nil {
		return nil, err
	}
	return a.bot.Journal(before), nil
}
func (a *App) OpenBotJournalFolder() error {
	if err := a.readyBot(); err != nil {
		return err
	}
	dir, err := a.bot.JournalDirectory()
	if err != nil {
		return err
	}
	return apps.OpenFile(dir, false)
}

func (a *App) ForgetBotJournalEntry(day string, index int, text string) error {
	if err := a.readyBot(); err != nil {
		return err
	}
	return a.bot.ForgetJournalEntry(day, index, text)
}
func (a *App) MarkBotRead() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.MarkRead()
}
func (a *App) ClearBot() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.Clear()
}
func (a *App) StartBotComputer() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.StartComputer(), nil
}
func (a *App) StopBotComputer() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.StopComputer(), nil
}
func (a *App) EraseBotComputer() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.EraseComputer()
}
func (a *App) StartBotDesktop() (core.BotState, error) {
	if err := a.readyBot(); err != nil {
		return core.BotState{}, err
	}
	return a.bot.StartDesktop(), nil
}
func (a *App) BotScreen() (string, error) {
	if err := a.readyBot(); err != nil {
		return "", err
	}
	return a.bot.Screen(a.ctx)
}
func (a *App) BotScreenInput(name string, input core.BotInput) error {
	if err := a.readyBot(); err != nil {
		return err
	}
	return a.bot.ScreenInput(a.ctx, name, input)
}

// botBadge is whether the Dock icon shows the bot's unread mark: 0 unknown, 1 off, 2 on.
var botBadge atomic.Int32

// dockBadge marks the Dock icon while the bot has a reply the user has not read.
func dockBadge(bot core.BotState) {
	want, label := int32(1), ""
	if bot.Unread {
		want, label = 2, "•"
	}
	if botBadge.Swap(want) != want {
		appearance.SetDockBadge(label)
	}
}

// CreateDeck starts an agent session that builds a slide deck in the repository.
func (a *App) CreateDeck(workspace, repository, agent, name, profileID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CreateDeck(workspace, repository, agent, name, profileID)
}

// ExportDeckPDF asks where to save the deck and prints its slides there. An empty path means
// the user cancelled.
func (a *App) ExportDeckPDF(id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	name, slides, err := a.store.DeckSlides(id)
	if err != nil {
		return "", err
	}
	if len(slides) == 0 {
		return "", errors.New("The deck has no slides yet.")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Download Deck as PDF",
		DefaultFilename: name + ".pdf",
		Filters:         []runtime.FileFilter{{DisplayName: "PDF", Pattern: "*.pdf"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pdf") {
		path += ".pdf"
	}
	if err = deckpdf.Write(slides, 1920, 1080, path); err != nil {
		return "", err
	}
	return path, nil
}

// ExportDeckPPTX asks where to save the deck and writes each slide there as a full-slide
// picture in a PowerPoint file. An empty path means the user cancelled.
func (a *App) ExportDeckPPTX(id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	name, slides, err := a.store.DeckSlides(id)
	if err != nil {
		return "", err
	}
	if len(slides) == 0 {
		return "", errors.New("The deck has no slides yet.")
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Download Deck as PowerPoint",
		DefaultFilename: name + ".pptx",
		Filters:         []runtime.FileFilter{{DisplayName: "PowerPoint", Pattern: "*.pptx"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pptx") {
		path += ".pptx"
	}
	folder, err := os.MkdirTemp("", "orchestra-deck-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(folder)
	if err = deckpdf.Images(slides, 1920, 1080, folder); err != nil {
		return "", err
	}
	images := make([]string, len(slides))
	for i := range slides {
		images[i] = filepath.Join(folder, fmt.Sprintf("slide-%d.png", i+1))
	}
	if err = deckpptx.Write(images, name, path); err != nil {
		return "", err
	}
	return path, nil
}

// OpenExportedFile opens an exported document with its default app, or reveals it in the file manager.
func (a *App) OpenExportedFile(path string, reveal bool) error {
	if !filepath.IsAbs(path) {
		return errors.New("The exported file path must be absolute.")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf", ".pptx":
	default:
		return errors.New("Only PDF and PowerPoint exports can be opened here.")
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("The exported file is not a regular file.")
	}
	return apps.OpenFile(path, reveal)
}

// OpenURL opens an http(s) address in the system browser. Wails' own opener rejects
// addresses containing characters such as parentheses or semicolons.
func (a *App) OpenURL(raw string) error {
	u, err := url.Parse(raw)
	// The built-in browser shows local HTML files by their file:// address.
	if err == nil && u.Scheme == "file" {
		path, err := core.BrowserLocalFile(raw)
		if err != nil {
			return err
		}
		return apps.OpenInBrowser(path)
	}
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("Only http and https addresses can be opened.")
	}
	return apps.OpenInBrowser(u.String())
}

// WriteDeckSlide saves a slide whose text the user edited in the deck view.
func (a *App) WriteDeckSlide(id, name, content string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.WriteDeckSlide(id, name, content)
}

// ReorderDeck renames a deck's slides into the order the user dragged them to.
func (a *App) ReorderDeck(id string, names []string) ([]string, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.store.ReorderDeck(id, names)
}

// CreateDoc starts an agent session that writes a Markdown document in the repository.
func (a *App) CreateDoc(workspace, repository, agent, name, profileID string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.CreateDoc(workspace, repository, agent, name, profileID)
}

// ExportDoc asks where to save the document's Markdown file and copies it there. An empty path
// means the user cancelled.
func (a *App) ExportDoc(id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	file, content, err := a.store.DocContent(id)
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Download Document as Markdown",
		DefaultFilename: file,
		Filters:         []runtime.FileFilter{{DisplayName: "Markdown", Pattern: "*.md"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".md" && ext != ".markdown" {
		path += ".md"
	}
	if err = os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// ExportDocPDF asks where to save the document as a PDF and prints html, the document as the doc
// view renders it, there. An empty path means the user cancelled.
func (a *App) ExportDocPDF(id, html string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	file, _, err := a.store.DocContent(id)
	if err != nil {
		return "", err
	}
	path, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
		Title:           "Download Document as PDF",
		DefaultFilename: strings.TrimSuffix(file, filepath.Ext(file)) + ".pdf",
		Filters:         []runtime.FileFilter{{DisplayName: "PDF", Pattern: "*.pdf"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.HasSuffix(strings.ToLower(path), ".pdf") {
		path += ".pdf"
	}
	// A PDF from an earlier download would hide a failed print.
	if err = os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err = deckpdf.Document(html, path); err != nil {
		return "", err
	}
	return path, nil
}

// WriteDoc saves the document the user edited, unless it changed since previous was read.
func (a *App) WriteDoc(id, content, previous string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.store.WriteDoc(id, content, previous)
}
