package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// repositoryName keeps worktree paths readable. Non-repositories fall back to the repository ID
// and are rejected by createSessionWorktree.
func repositoryName(repo *Repository) string {
	root, err := runCommand(repo.Directory, "git", "rev-parse", "--show-toplevel")
	if name := filepath.Base(strings.TrimSpace(string(root))); err == nil && name != "." && name != string(filepath.Separator) {
		return name
	}
	return repo.ID
}

// gitTopLevel returns the repository root. Git runs in the C locale so isNotGitRepository
// can recognize its message whatever language the user's Git speaks.
func gitTopLevel(directory string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	root, err := runCommandEnv(ctx, directory, "git", nil, map[string]string{"LC_ALL": "C"}, "rev-parse", "--show-toplevel")
	return strings.TrimSpace(string(root)), err
}

// isNotGitRepository separates a folder outside any repository from missing Git,
// permission problems and other Git failures.
func isNotGitRepository(err error) bool {
	return err != nil && strings.Contains(err.Error(), "not a git repository")
}

// InitializeGitRepository runs git init in a workspace repository's folder, only when it is not
// already inside a Git repository. It never stages, commits, configures identity or adds remotes.
func (s *Store) InitializeGitRepository(workspaceID, repositoryID string) (State, error) {
	// Holding the lock serializes repeated requests, so a second one sees the new repository.
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	repo, err := s.repositoryLocked(p, repositoryID)
	if err != nil {
		return State{}, err
	}
	root, err := gitTopLevel(repo.Directory)
	if err == nil {
		return State{}, fmt.Errorf("The folder is already in the Git repository at %s.", root)
	}
	if !isNotGitRepository(err) {
		return State{}, fmt.Errorf("Could not check the folder: %w", err)
	}
	if _, err = runCommand(repo.Directory, "git", "init"); err != nil {
		s.log.Warn("git init failed", "workspace", p.ID, "error", err)
		return State{}, fmt.Errorf("Could not initialize Git: %w", err)
	}
	s.log.Info("git repository initialized", "workspace", p.ID)
	return s.snapshotLocked(), nil
}

// CanCreateWorktree reports whether New Session can offer a worktree. Only a folder outside
// any repository is ruled out; other Git failures still surface when the session starts.
func (s *Store) CanCreateWorktree(workspaceID, repositoryID string) (bool, error) {
	repo, err := s.workspaceRepository(workspaceID, repositoryID)
	if err != nil {
		return false, err
	}
	_, err = gitTopLevel(repo.Directory)
	return !isNotGitRepository(err), nil
}

// maxBranchSlug keeps generated branch names short enough to read in the sidebar.
const maxBranchSlug = 48

// accents folds common accented letters so "Corrigir validação" reads corrigir-validacao.
var accents = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n", "ß", "ss",
)

// branchSlug turns a session name into lowercase words joined by hyphens. It keeps only
// ASCII letters and digits, so the result is always a valid branch name component.
func branchSlug(name string) string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.ToLower(name)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	slug := strings.TrimSuffix(b.String(), "-")
	if len(slug) > maxBranchSlug {
		slug = slug[:maxBranchSlug]
		if cut := strings.LastIndexByte(slug, '-'); cut > 0 {
			slug = slug[:cut]
		}
	}
	return slug
}

func branchExists(directory, branch string) bool {
	_, err := runCommand(directory, "git", "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// checkBranchName accepts the names git branch would create, but no option-like names.
func checkBranchName(directory, branch string) error {
	if branch == "HEAD" || strings.HasPrefix(branch, "-") {
		return fmt.Errorf("%q is not a valid branch name.", branch)
	}
	if _, err := runCommand(directory, "git", "check-ref-format", "refs/heads/"+branch); err != nil {
		return fmt.Errorf("%q is not a valid branch name.", branch)
	}
	return nil
}

// WorktreeBranches lists what a new session worktree can start from. Current is the
// checked-out branch, empty when detached; Branches holds the other local branches, then
// remote ones.
type WorktreeBranches struct {
	Current  string   `json:"current"`
	Branches []string `json:"branches"`
}

// WorktreeBranches reads a repository's branches for New Session's base choice.
func (s *Store) WorktreeBranches(workspaceID, repositoryID string) (WorktreeBranches, error) {
	repo, err := s.workspaceRepository(workspaceID, repositoryID)
	if err != nil {
		return WorktreeBranches{}, err
	}
	directory := repo.Directory
	result := WorktreeBranches{Branches: []string{}}
	if current, err := runCommand(directory, "git", "branch", "--show-current"); err == nil {
		result.Current = strings.TrimSpace(string(current))
	}
	refs, err := runCommand(directory, "git", "for-each-ref", "--format=%(refname)", "refs/heads", "refs/remotes")
	if err != nil {
		return result, nil
	}
	for _, ref := range strings.Split(strings.TrimSpace(string(refs)), "\n") {
		name, local := strings.CutPrefix(ref, "refs/heads/")
		if !local {
			name, _ = strings.CutPrefix(ref, "refs/remotes/")
		}
		if name != "" && name != result.Current && !strings.HasSuffix(ref, "/HEAD") {
			result.Branches = append(result.Branches, name)
		}
	}
	return result, nil
}

// Worktrees share Git history but never copy uncommitted workspace changes. The session
// branch starts at base, a branch or other commit name, or at HEAD when base is empty.
// It returns the working folder and the commit the session branch starts from.
func createSessionWorktree(directory, destination, branch, base string) (string, string, error) {
	root, err := gitTopLevel(directory)
	if isNotGitRepository(err) {
		// New Session offers Initialize Git Repository for this message; keep it stable.
		return "", "", fmt.Errorf("A worktree requires a Git repository: %w", err)
	}
	if err != nil {
		return "", "", fmt.Errorf("Could not read the workspace's Git repository: %w", err)
	}
	if base == "" {
		head, err := runCommand(directory, "git", "rev-parse", "--verify", "HEAD^{commit}")
		if err != nil {
			return "", "", fmt.Errorf("Commit the repository before creating a worktree: %w", err)
		}
		base = strings.TrimSpace(string(head))
	} else {
		commit, err := runCommand(directory, "git", "rev-parse", "--verify", "--quiet", base+"^{commit}")
		if err != nil || strings.HasPrefix(base, "-") {
			return "", "", fmt.Errorf("The base branch %s does not exist.", base)
		}
		base = strings.TrimSpace(string(commit))
	}
	// Resolve symlinks so a folder opened through /var or another alias keeps its subfolder.
	folder, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return "", "", err
	}
	repositoryDirectory, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", err
	}
	relative, err := filepath.Rel(repositoryDirectory, folder)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", "", errors.New("The repository folder is outside the Git repository.")
	}
	if branchExists(directory, branch) {
		return "", "", fmt.Errorf("The branch %s already exists. Choose another name.", branch)
	}
	if _, err = os.Lstat(destination); !os.IsNotExist(err) {
		return "", "", errors.New("The session worktree folder already exists or is inaccessible.")
	}
	if err = os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return "", "", err
	}
	if _, err = runCommand(directory, "git", "worktree", "add", "-b", branch, "--", destination, base); err != nil {
		// Git normally rolls back failed checkouts. Also handle interruption after registration.
		if _, statErr := os.Stat(destination); statErr == nil {
			if cleanupErr := removeSessionWorktree(directory, destination, branch); cleanupErr != nil {
				return "", "", fmt.Errorf("%w; worktree cleanup failed at %s: %v", err, destination, cleanupErr)
			}
		} else if _, branchErr := runCommand(directory, "git", "show-ref", "--verify", "refs/heads/"+branch); branchErr == nil {
			if _, cleanupErr := runCommand(directory, "git", "branch", "-d", "--", branch); cleanupErr != nil {
				return "", "", fmt.Errorf("%w; branch cleanup failed: %v", err, cleanupErr)
			}
		}
		return "", "", err
	}
	workingDirectory := filepath.Join(destination, relative)
	if info, statErr := os.Stat(workingDirectory); statErr != nil || !info.IsDir() {
		err = errors.New("The workspace subfolder does not exist in the current commit. Commit it before creating a worktree.")
		if cleanupErr := removeSessionWorktree(directory, destination, branch); cleanupErr != nil {
			return "", "", fmt.Errorf("%w; worktree cleanup failed at %s: %v", err, destination, cleanupErr)
		}
		return "", "", err
	}
	return workingDirectory, base, nil
}

// Only used to roll back creation. Never force removal of a checkout with user changes.
func removeSessionWorktree(directory, destination, branch string) error {
	if _, err := runCommand(directory, "git", "worktree", "remove", "--", destination); err != nil {
		return err
	}
	_, err := runCommand(directory, "git", "branch", "-d", "--", branch)
	return err
}

// cleanSessionWorktree returns the checkout root only when nothing uncommitted would be lost.
func cleanSessionWorktree(workingDirectory string) (string, error) {
	root, err := runCommand(workingDirectory, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("The session worktree is no longer available: %w", err)
	}
	status, err := runCommand(workingDirectory, "git", "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if len(strings.TrimSpace(string(status))) > 0 {
		return "", errors.New("The session worktree has uncommitted changes. Commit or discard them before removing it.")
	}
	return strings.TrimSpace(string(root)), nil
}

// discardSessionWorktree never forces removal, and keeps an unmerged branch so its commits survive.
// An unmerged branch is expected, so its failure is only logged at debug level.
func discardSessionWorktree(directory, destination, branch string, log *slog.Logger) error {
	if _, err := runCommand(directory, "git", "worktree", "remove", "--", destination); err != nil {
		return err
	}
	if _, err := runCommand(directory, "git", "branch", "-d", "--", branch); err != nil {
		log.Debug("worktree branch kept", "branch", branch, "error", err)
	}
	return nil
}

// registeredCheckoutRoot returns the checkout Git registered for a session folder, even when
// that folder is gone. It returns "" when no registered checkout contains the folder.
func registeredCheckoutRoot(directory, folder string) string {
	if directory == "" {
		return ""
	}
	out, err := runCommand(directory, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	folder = resolveExistingPrefix(folder)
	root := ""
	for _, line := range strings.Split(string(out), "\n") {
		path, ok := strings.CutPrefix(line, "worktree ")
		if ok && strings.HasPrefix(folder, directoryIdentity(path)+string(filepath.Separator)) && len(path) > len(root) {
			root = path
		}
	}
	return root
}

// resolveExistingPrefix resolves symlinks in the part of path that exists, so a missing folder
// compares equal to the resolved paths Git reports.
func resolveExistingPrefix(path string) string {
	rest := ""
	for {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		rest = filepath.Join(filepath.Base(path), rest)
		path = parent
	}
}

// pruneMissingWorktree drops Git's record of a checkout whose folder is already gone. It keeps
// an unmerged branch so its commits survive. Failures only leave stale metadata behind, so
// they are logged instead of blocking the close.
func pruneMissingWorktree(directory, branch string, log *slog.Logger) {
	if _, err := runCommand(directory, "git", "worktree", "prune"); err != nil {
		log.Warn("worktree prune failed", "directory", directory, "error", err)
		return
	}
	if branch == "" {
		return
	}
	if _, err := runCommand(directory, "git", "branch", "-d", "--", branch); err != nil {
		log.Debug("worktree branch kept", "branch", branch, "error", err)
	}
}

// defaultBranch names the branch origin/HEAD points to, falling back to main, then master.
func defaultBranch(directory string) (string, error) {
	if head, err := runCommand(directory, "git", "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil {
		if branch := strings.TrimPrefix(strings.TrimSpace(string(head)), "origin/"); branch != "" {
			return branch, nil
		}
	}
	for _, branch := range []string{"main", "master"} {
		if _, err := runCommand(directory, "git", "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+branch); err == nil {
			return branch, nil
		}
	}
	return "", errors.New("The repository has no origin default branch.")
}

// localMainBehind counts the commits local main lacks from origin. It reads fetched refs only.
func localMainBehind(directory string) (string, int, error) {
	branch, err := defaultBranch(directory)
	if err != nil {
		return "", 0, err
	}
	count, err := runCommand(directory, "git", "rev-list", "--count", "refs/heads/"+branch+"..refs/remotes/origin/"+branch)
	if err != nil {
		return branch, 0, err
	}
	behind, err := strconv.Atoi(strings.TrimSpace(string(count)))
	return branch, behind, err
}

// updateLocalMain fetches the default branch and fast-forwards local main only when nothing
// local would be lost: no local-only commits, and a clean checkout wherever it is checked out.
// It never rebases, resets, stashes or forces.
func updateLocalMain(directory string) (string, error) {
	branch, err := defaultBranch(directory)
	if err != nil {
		return "", err
	}
	if _, err = runCommand(directory, "git", "fetch", "--quiet", "--no-tags", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch); err != nil {
		return branch, err
	}
	local, err := runCommand(directory, "git", "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if err != nil {
		// No local branch to keep up to date.
		return branch, nil
	}
	remote, err := runCommand(directory, "git", "rev-parse", "--verify", "refs/remotes/origin/"+branch+"^{commit}")
	if err != nil {
		return branch, err
	}
	localCommit, remoteCommit := strings.TrimSpace(string(local)), strings.TrimSpace(string(remote))
	if localCommit == remoteCommit {
		return branch, nil
	}
	if _, err = runCommand(directory, "git", "merge-base", "--is-ancestor", localCommit, remoteCommit); err != nil {
		return branch, fmt.Errorf("Local %s has commits that are not on origin, so it was not updated.", branch)
	}
	checkout, err := branchCheckout(directory, branch)
	if err != nil {
		return branch, err
	}
	if checkout == "" {
		_, err = runCommand(directory, "git", "update-ref", "refs/heads/"+branch, remoteCommit, localCommit)
		return branch, err
	}
	status, err := runCommand(checkout, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return branch, err
	}
	if len(strings.TrimSpace(string(status))) > 0 {
		return branch, fmt.Errorf("Local %s has uncommitted changes, so it was not updated.", branch)
	}
	_, err = runCommand(checkout, "git", "merge", "--ff-only", "--quiet", remoteCommit)
	return branch, err
}

// branchCheckout returns the worktree that has branch checked out, or "" when none does.
func branchCheckout(directory, branch string) (string, error) {
	list, err := runCommand(directory, "git", "worktree", "list", "--porcelain")
	if err != nil {
		return "", err
	}
	path := ""
	for _, line := range strings.Split(string(list), "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			path = p
		} else if line == "branch refs/heads/"+branch {
			return path, nil
		}
	}
	return "", nil
}
