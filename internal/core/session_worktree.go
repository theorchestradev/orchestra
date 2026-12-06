package core

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

func (sess *Session) effectiveWorktree() string {
	if sess.AdoptedDirectory != "" {
		return sess.AdoptedDirectory
	}
	return sess.WorktreeDirectory
}

func directoryIdentity(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

type directorySession struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func directorySessions(workspaces []*Workspace) map[string][]directorySession {
	directories := make(map[string][]directorySession)
	for _, workspace := range workspaces {
		for _, sess := range workspace.Sessions {
			path := sess.effectiveWorktree()
			if path == "" {
				for _, repo := range workspace.Repositories {
					if repo.ID == sess.RepositoryID {
						path = repo.Directory
						break
					}
				}
			}
			if path == "" {
				continue
			}
			status := "inactive"
			if sess.Running {
				status = "running"
			} else if sess.Restored && sess.HasLaunched && sess.Activity == "unknown" {
				status = "unknown"
			}
			path = directoryIdentity(path)
			directories[path] = append(directories[path], directorySession{sess.ID, sess.Name, status})
		}
	}
	return directories
}

func otherDirectorySessions(sessions []directorySession, id string) []directorySession {
	others := make([]directorySession, 0, max(0, len(sessions)-1))
	for _, sess := range sessions {
		if sess.ID != id {
			others = append(others, sess)
		}
	}
	return others
}

func (s *Store) removingWorktreeLocked(path string) bool {
	for _, removing := range s.closing {
		if path == removing {
			return true
		}
	}
	return false
}

// setSessionWorktreeLocked records a checkout change reported by the CLI.
func (s *Store) setSessionWorktreeLocked(id, path string, force bool) (map[string]any, error) {
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		return nil, err
	}
	if s.closing[id] != "" {
		return nil, errSessionClosing
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("An absolute worktree path is required.")
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if s.removingWorktreeLocked(path) {
		return nil, errors.New("Orchestra is removing this checkout.")
	}
	// Read registrations from the session's repository, not from the proposed
	// checkout. The NUL format preserves paths containing whitespace.
	list, err := runCommand(repo.Directory, "git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	registered := false
	for _, field := range strings.Split(string(list), "\x00") {
		if entry, ok := strings.CutPrefix(field, "worktree "); ok && path == directoryIdentity(entry) {
			registered = true
			break
		}
	}
	if !registered {
		return nil, errors.New("The path is not a registered worktree of this session’s repository.")
	}
	top, err := runCommand(path, "git", "rev-parse", "--show-toplevel")
	if err != nil || directoryIdentity(strings.TrimSuffix(string(top), "\n")) != path {
		return nil, errors.New("The registered worktree is unavailable.")
	}
	commonDir := func(directory string) string {
		data, err := runCommand(directory, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
		if err != nil {
			return ""
		}
		return directoryIdentity(strings.TrimSuffix(string(data), "\n"))
	}
	if common := commonDir(path); common == "" || common != commonDir(repo.Directory) {
		return nil, errors.New("The worktree belongs to a different Git repository.")
	}
	others := otherDirectorySessions(directorySessions(s.state.Workspaces)[path], id)
	result := map[string]any{"id": id, "directory": path, "sharedWith": others}
	current := sess.effectiveWorktree()
	if current == "" {
		current = repo.Directory
	}
	if directoryIdentity(current) == path {
		return result, nil
	}
	if len(others) != 0 && !force {
		conflicts := make([]string, 0, len(others))
		for _, other := range others {
			conflicts = append(conflicts, fmt.Sprintf("%s (%s, %s)", other.Name, other.ID, other.Status))
		}
		return nil, fmt.Errorf("Worktree %s is associated with %s. Use --force to share it.", path, strings.Join(conflicts, ", "))
	}
	previous := *sess
	original := sess.WorktreeDirectory
	if original == "" {
		original = repo.Directory
	}
	sess.AdoptedDirectory = path
	if directoryIdentity(original) == path {
		sess.AdoptedDirectory = ""
	}
	sess.DirectoryRevision++
	if err := s.saveLocked(); err != nil {
		*sess = previous
		return nil, err
	}
	s.changedLocked()
	return result, nil
}
