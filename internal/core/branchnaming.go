package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// BranchNaming chooses how Orchestra names the branch of a new session worktree; the worktree
// folder is derived from that branch. The zero value keeps orchestra/<session name>.
type BranchNaming struct {
	// Format is "" (orchestra/<session name>), "identifier-title", "username", "type" or "custom".
	Format string `json:"format,omitempty"`
	// Template is the custom format, such as {username}/{identifier}-{title}.
	Template string `json:"template,omitempty"`
	// Username and Type are what the user enters. Orchestra never reads them from the system or
	// an account, and never infers a type from an item.
	Username string `json:"username,omitempty"`
	Type     string `json:"type,omitempty"`
}

// branchFormats are the presets' templates.
var branchFormats = map[string]string{
	"identifier-title": "{identifier}-{title}",
	"username":         "{username}/{identifier}-{title}",
	"type":             "{type}/{identifier}-{title}",
}

var branchVariables = []string{"username", "identifier", "title", "type"}

const (
	maxBranchTemplate = 100
	// maxBranchValue keeps a username, type or identifier from crowding out the title.
	maxBranchValue = 32
	// maxWorktreeFolder stays well below the 255-byte file name limit.
	maxWorktreeFolder = 100
)

func (n BranchNaming) template() string {
	if n.Format == "custom" {
		return n.Template
	}
	return branchFormats[n.Format]
}

// parseBranchTemplate splits a template into literal text and {variable} names.
func parseBranchTemplate(template string) ([]string, error) {
	if strings.TrimSpace(template) == "" {
		return nil, errors.New("Enter a custom format, such as {username}/{identifier}-{title}.")
	}
	if len(template) > maxBranchTemplate {
		return nil, fmt.Errorf("Keep the custom format under %d characters.", maxBranchTemplate)
	}
	var parts []string
	varying := false
	for rest := template; rest != ""; {
		if open := strings.IndexAny(rest, "{}"); open != 0 {
			literal := rest
			if open > 0 {
				literal = rest[:open]
			}
			for _, r := range literal {
				if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/", r)) {
					return nil, fmt.Errorf("%q can't be in a branch format. Outside variables, use letters, digits, ., _, - and /.", string(r))
				}
			}
			parts = append(parts, literal)
			rest = rest[len(literal):]
			continue
		}
		end := strings.IndexByte(rest, '}')
		if rest[0] == '}' || end < 0 {
			return nil, errors.New("Write each variable in braces, such as {title}.")
		}
		name := rest[1:end]
		known := false
		for _, v := range branchVariables {
			known = known || v == name
		}
		if !known {
			return nil, fmt.Errorf("{%s} is not a variable. Use {username}, {identifier}, {title} or {type}.", name)
		}
		varying = varying || name == "identifier" || name == "title"
		parts = append(parts, "{"+name+"}")
		rest = rest[end+1:]
	}
	if !varying {
		return nil, errors.New("Include {identifier} or {title} so each session gets its own branch.")
	}
	return parts, nil
}

// validate rejects formats that could never make a valid branch name.
func (n BranchNaming) validate() error {
	if n.Format != "" && n.Format != "custom" && branchFormats[n.Format] == "" {
		return errors.New("Unknown branch naming format.")
	}
	for _, value := range []string{n.Username, n.Type} {
		if len(value) > 100 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return errors.New("Invalid branch naming value.")
		}
	}
	if n.Format == "" {
		return nil
	}
	if _, err := parseBranchTemplate(n.template()); err != nil {
		return err
	}
	sample := map[string]string{"username": "user", "identifier": "eng-123", "title": "title", "type": "type"}
	branch, _ := n.render(sample)
	return validBranchName(branch)
}

// render fills the template. It returns the first variable without a value instead of a branch.
func (n BranchNaming) render(values map[string]string) (string, string) {
	parts, err := parseBranchTemplate(n.template())
	if err != nil {
		return "", ""
	}
	var b strings.Builder
	for _, part := range parts {
		if name, ok := strings.CutPrefix(part, "{"); ok {
			name = strings.TrimSuffix(name, "}")
			if values[name] == "" {
				return "", name
			}
			b.WriteString(values[name])
		} else {
			b.WriteString(part)
		}
	}
	return b.String(), ""
}

// validBranchName applies Git's branch name rules (git check-ref-format) without running Git,
// so previews can explain an invalid name as it is typed.
func validBranchName(branch string) error {
	invalid := fmt.Errorf("%q is not a valid branch name.", branch)
	if branch == "" || branch == "HEAD" || branch == "@" || strings.HasPrefix(branch, "-") ||
		strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") ||
		strings.Contains(branch, "//") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") ||
		strings.ContainsAny(branch, " ~^:?*[\\") || strings.IndexFunc(branch, unicode.IsControl) >= 0 {
		return invalid
	}
	for _, component := range strings.Split(branch, "/") {
		if strings.HasPrefix(component, ".") || strings.HasSuffix(component, ".lock") {
			return invalid
		}
	}
	return nil
}

// slugValue is branchSlug with a shorter limit, for values that share the branch with a title.
func slugValue(value string) string {
	slug := branchSlug(value)
	if len(slug) > maxBranchValue {
		slug = strings.TrimRight(slug[:maxBranchValue], "-")
	}
	return slug
}

// branchValues are a new session's variable values. The identifier follows the item's
// provider: a GitHub issue or pull request is its number in the repository, a Linear or Jira
// issue its key, such as eng-123. A session without an item uses its name as the title.
func branchValues(n BranchNaming, sessionName string, workItem *WorkItemReference) map[string]string {
	values := map[string]string{"username": slugValue(n.Username), "type": slugValue(n.Type)}
	if workItem == nil {
		values["title"] = branchSlug(sessionName)
		return values
	}
	values["title"] = branchSlug(workItem.Title)
	if workItem.Provider == "github" && workItem.Number > 0 {
		values["identifier"] = strconv.Itoa(workItem.Number)
	} else {
		values["identifier"] = slugValue(workItem.Identifier)
	}
	return values
}

// generatedBranch is the branch a format names before collisions are resolved. When a variable
// has no value it falls back to orchestra/<session name> and says why.
func generatedBranch(n BranchNaming, sessionName, agent string, workItem *WorkItemReference) (string, string) {
	fallback := func() string {
		slug := branchSlug(sessionName)
		if slug == "" {
			slug = agent
		}
		return "orchestra/" + slug
	}
	if n.Format == "" {
		return fallback(), ""
	}
	branch, missing := n.render(branchValues(n, sessionName, workItem))
	switch {
	case missing == "identifier" && workItem == nil:
		return fallback(), "The session has no work item, so it has no {identifier}."
	case missing == "username" || missing == "type":
		return fallback(), fmt.Sprintf("Enter a %s in Branch Naming to fill {%s}.", missing, missing)
	case missing != "":
		return fallback(), fmt.Sprintf("The work item has no {%s}.", missing)
	case validBranchName(branch) != nil:
		return fallback(), fmt.Sprintf("The format makes %q, which is not a valid branch name.", branch)
	}
	return branch, ""
}

// uniqueBranch adds -2, -3 and so on so that an existing branch is never reused.
func uniqueBranch(directory, branch string) string {
	candidate := branch
	for n := 2; branchExists(directory, candidate); n++ {
		candidate = fmt.Sprintf("%s-%d", branch, n)
	}
	return candidate
}

// worktreeFolderName derives one folder name from a branch: without the orchestra/ prefix,
// with separators and other characters a folder name should not hold as hyphens, and no longer
// than maxWorktreeFolder. Different branches can share a name; worktreeFolder disambiguates.
func worktreeFolderName(branch string) string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.TrimPrefix(branch, "orchestra/")) {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	name := b.String()
	if len(name) > maxWorktreeFolder {
		name = name[:maxWorktreeFolder]
	}
	if name = strings.Trim(name, ".-"); name == "" {
		name = "session"
	}
	return name
}

// worktreeFolder names a session checkout in parent after its branch. It adds -2, -3 and so on
// so an existing folder is never reused; other errors are left for createSessionWorktree.
func worktreeFolder(parent, branch string) string {
	name := worktreeFolderName(branch)
	folder := filepath.Join(parent, name)
	for n := 2; ; n++ {
		if _, err := os.Lstat(folder); err != nil {
			return folder
		}
		folder = filepath.Join(parent, fmt.Sprintf("%s-%d", name, n))
	}
}

// effectiveBranchNaming is the workspace's override, or else the global setting.
func (s *Store) effectiveBranchNamingLocked(p *Workspace) BranchNaming {
	if p.BranchNaming != nil {
		return *p.BranchNaming
	}
	return s.state.Preferences.BranchNaming
}

// SetWorkspaceBranchNaming overrides the branch naming of the workspace's new sessions; nil
// returns it to the global setting.
func (s *Store) SetWorkspaceBranchNaming(workspaceID string, naming *BranchNaming) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	if naming != nil {
		if err = naming.validate(); err != nil {
			return State{}, err
		}
		copied := *naming
		naming = &copied
	}
	previous := p.BranchNaming
	p.BranchNaming = naming
	if err = s.saveLocked(); err != nil {
		p.BranchNaming = previous
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// BranchExample is one of the sample sessions Branch Naming previews.
type BranchExample struct {
	Label    string `json:"label"`
	Branch   string `json:"branch"`
	Folder   string `json:"folder"`
	Fallback string `json:"fallback,omitempty"`
}

// BranchNamingPreview is what Branch Naming shows for a format being edited.
type BranchNamingPreview struct {
	Error    string          `json:"error,omitempty"`
	Examples []BranchExample `json:"examples"`
}

// PreviewBranchNaming names sample sessions for each provider and one without a work item.
func PreviewBranchNaming(n BranchNaming) BranchNamingPreview {
	preview := BranchNamingPreview{Examples: []BranchExample{}}
	if err := n.validate(); err != nil {
		preview.Error = err.Error()
		return preview
	}
	samples := []struct {
		label, name string
		item        *WorkItemReference
	}{
		{"Linear issue ENG-123", "ENG-123 Fix login error", &WorkItemReference{Provider: "linear", Identifier: "ENG-123", Title: "Fix login error"}},
		{"GitHub issue #42", "#42 Fix login error", &WorkItemReference{Provider: "github", Identifier: "#42", Number: 42, Title: "Fix login error"}},
		{"Session without a work item", "Claude Code 1", nil},
	}
	for _, sample := range samples {
		branch, fallback := generatedBranch(n, sample.name, "claude", sample.item)
		preview.Examples = append(preview.Examples, BranchExample{sample.label, branch, worktreeFolderName(branch), fallback})
	}
	return preview
}

// NewBranch is the branch and worktree folder a new session would get now.
type NewBranch struct {
	Branch string `json:"branch"`
	// Folder is the worktree folder's name, and Directory its full path.
	Folder    string `json:"folder"`
	Directory string `json:"directory"`
	// Fallback says why the format was not applied; Error why branch cannot be used.
	Fallback string `json:"fallback,omitempty"`
	Error    string `json:"error,omitempty"`
}

// NewSessionBranch previews New Session's and Work on's branch, resolving collisions the way
// creating the session will. branch is the name the user typed; empty uses the format.
// Creation checks again, since another branch or folder can appear in between.
func (s *Store) NewSessionBranch(workspaceID, repositoryID, agent, sessionName string, workItem *WorkItemReference, branch string) (NewBranch, error) {
	s.mu.Lock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		s.mu.Unlock()
		return NewBranch{}, err
	}
	repo, err := s.newSessionRepositoryLocked(p, repositoryID)
	if err != nil {
		s.mu.Unlock()
		return NewBranch{}, err
	}
	r, worktreesDir := *repo, s.worktreesDir
	naming := s.effectiveBranchNamingLocked(p)
	if sessionName = clampSessionName(sessionName); sessionName == "" {
		sessionName = s.defaultSessionNameLocked(p, agent)
	}
	s.mu.Unlock()
	// Git runs outside the lock so previews never stall session output.
	directory, parent := r.Directory, filepath.Join(worktreesDir, repositoryName(&r))
	result := NewBranch{}
	if branch = strings.TrimSpace(branch); branch != "" {
		result.Branch = branch
		if err := validBranchName(branch); err != nil {
			result.Error = err.Error()
		} else if branchExists(directory, branch) {
			result.Error = fmt.Sprintf("The branch %s already exists. Choose another name.", branch)
		}
	} else {
		result.Branch, result.Fallback = generatedBranch(naming, sessionName, agent, workItem)
		result.Branch = uniqueBranch(directory, result.Branch)
	}
	result.Directory = worktreeFolder(parent, result.Branch)
	result.Folder = filepath.Base(result.Directory)
	return result, nil
}
