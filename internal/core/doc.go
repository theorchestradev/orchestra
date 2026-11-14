package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// maxDocSize matches what SessionFiles previews, so the doc view can always read what it saves.
const maxDocSize = 256 * 1024

// CreateDoc starts an agent session that writes a Markdown document in a new file under the
// repository's docs/ folder. The agent writes the document; the user edits it beside the terminal.
func (s *Store) CreateDoc(workspaceID, repositoryID, agent, name, topic, profileID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if agent == terminalAgent {
		return State{}, errors.New("Choose an agent to write the document.")
	}
	if name = clampSessionName(name); name == "" {
		return State{}, errors.New("Name the document.")
	}
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	repo, err := s.newSessionRepositoryLocked(p, repositoryID)
	if err != nil {
		return State{}, err
	}
	slug := branchSlug(name)
	if slug == "" {
		slug = "document"
	}
	file := "docs/" + slug + ".md"
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(repo.Directory, file)); errors.Is(err, os.ErrNotExist) {
			break
		}
		file = fmt.Sprintf("docs/%s-%d.md", slug, n)
	}
	path := filepath.Join(repo.Directory, file)
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return State{}, err
	}
	// O_EXCL never replaces a file that appeared since the check above.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return State{}, err
	}
	_, err = f.WriteString("# " + name + "\n")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return State{}, err
	}
	prompt := ""
	if spec := agentSpecs[agent]; spec == nil || !spec.NoInitialPrompt {
		prompt = docPrompt(file, topic)
	}
	state, err := s.createSessionLocked(p.ID, repo.ID, agent, name, prompt, false, nil, "", "", profileID, "", "", "", true)
	if err != nil {
		os.Remove(path)
		return State{}, err
	}
	sess := p.Sessions[len(p.Sessions)-1]
	sess.Doc = file
	if err = s.saveLocked(); err != nil {
		sess.Doc = ""
		return state, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

func docPrompt(file, topic string) string {
	prompt := fmt.Sprintf("We are writing a document together in %s, a Markdown file that Orchestra shows beside this terminal and reloads while it changes. Keep it GitHub Flavored Markdown without HTML or front matter, starting with its # title. Write the outline first, one ## heading per section, then fill in the sections in order, saving the file after each one so I can follow along. I may edit the file in Orchestra while you work, so read it again before changing it, and keep my edits unless I ask otherwise.", file)
	if topic = strings.TrimSpace(topic); topic != "" {
		return prompt + " The document: " + topic
	}
	return prompt + " Ask me what the document is about and who it is for before writing it."
}

// WriteDoc saves the document the user edited in the doc view. previous is the content the edit
// started from; when the file no longer matches it, the agent changed it meanwhile and nothing is
// written, so neither side's edit is lost.
func (s *Store) WriteDoc(id, content, previous string) error {
	s.mu.Lock()
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	doc, repository, worktree := sess.Doc, repo.Directory, sess.WorktreeDirectory
	s.mu.Unlock()
	if doc == "" {
		return errors.New("This session is not a document.")
	}
	if len(content) > maxDocSize {
		return errors.New("The document is too large to save (256 KB limit).")
	}
	root, err := sessionFolder(repository, worktree)
	if err != nil {
		return err
	}
	current, err := readSessionFiles(root, doc)
	if err != nil {
		return err
	}
	if current.Message != "" {
		return errors.New(current.Message)
	}
	if current.Content != previous {
		return errors.New("The document changed while you were editing. Your last change was not saved.")
	}
	// os.Root keeps the write inside the session folder, as reading does.
	folder, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer folder.Close()
	f, err := folder.OpenFile(doc, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
