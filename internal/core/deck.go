package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// deckContract tells the agent how Orchestra's deck view reads the slides it writes. What the
// deck is about and how it looks is up to the user, in the conversation.
func deckContract(folder string) string {
	return fmt.Sprintf(`You are building a slide deck with the user in the folder %s of this repository. Orchestra shows that folder as slides beside your conversation and reloads it while files change. The user tells you in the conversation what the deck is about, who it is for and how it should look; ask before writing slides when that is unclear.

- Before writing any file, tell the user in a short message what the deck will contain: its slides, their order and the visual direction. Then build it.
- Open the deck with a cover slide that has its title and subtitle, unless the user asks for none. The cover does not count toward a number of slides the user asks for.

- Write each slide as its own complete HTML document named with a two-digit order prefix: 01-cover.html, 02-agenda.html, and so on. Slides appear sorted by file name, so rename files to reorder them and delete a file to remove its slide. Write nothing else in the folder.
- Design every slide for a fixed 1920×1080 canvas with html, body { margin: 0; width: 1920px; height: 1080px; overflow: hidden; }. Orchestra scales slides to fit.
- Keep each slide self-contained: inline CSS, inline SVG and data: URLs for images. Slides cannot load other files, run scripts or load web fonts, so use system font stacks. Each file must stay under 256 KB.
- Keep one visual system across the deck: the same colors, type scale and margins on every slide.
- Build the deck in front of the user, one file at a time. Before writing a new slide, create its file empty: Orchestra shows an empty file as a placeholder for the slide being written. Then write that slide's content, and only then move on to the next slide. Edit a slide's file in place when it changes.
- For a whole deck, first write every slide as a quick draft with its title and key points, then refine the slides in order.
- The user can edit, move and resize slide text in Orchestra, which saves inline style attributes such as translate and width. Read a slide's file again before changing it, and keep those styles unless asked to change them. An element with visibility: hidden was deleted by the user and keeps its space so nothing else moves; leave it hidden.
- The user can reorder slides in Orchestra, which renames their files. List the folder again before relying on a slide's file name.`, folder)
}

// outputsFolder holds everything decks and documents write in a repository.
const outputsFolder = "orchestra-outputs"

// sessionContract combines Orchestra's capability note with a deck or document's
// file contract. Agents accepting system instructions receive it on launch/resume;
// output agents without that option receive the contract as their first message.
func sessionContract(sess *Session) string {
	note := browserAgentNote(sess)
	switch {
	case sess.Deck != "":
		return note + deckContract(sess.Deck)
	case sess.Doc != "":
		return note + docContract(sess.Doc)
	}
	return strings.TrimSpace(note)
}

// outputAgent checks that agent can receive the contract, and returns the first message that
// carries it when the agent has no system instructions.
func outputAgent(agent, kind string) (prompt bool, err error) {
	spec := agentSpecs[agent]
	switch {
	case agent == terminalAgent || spec == nil:
		return false, fmt.Errorf("Choose an agent to write the %s.", kind)
	case spec.SystemPrompt != nil:
		return false, nil
	case spec.NoInitialPrompt:
		return false, fmt.Errorf("%s cannot write a %s in Orchestra. Choose another agent.", spec.Name, kind)
	}
	return true, nil
}

// CreateDeck starts an agent session that builds a slide deck in a new
// orchestra-outputs/decks/ folder of the repository. The agent writes the slides; Orchestra only reads them.
func (s *Store) CreateDeck(workspaceID, repositoryID, agent, name, profileID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	firstMessage, err := outputAgent(agent, "deck")
	if err != nil {
		return State{}, err
	}
	if name = clampSessionName(name); name == "" {
		return State{}, errors.New("Name the deck.")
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
		slug = "deck"
	}
	folder := outputsFolder + "/decks/" + slug
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(repo.Directory, folder)); errors.Is(err, os.ErrNotExist) {
			break
		}
		folder = fmt.Sprintf("%s/decks/%s-%d", outputsFolder, slug, n)
	}
	directory := filepath.Join(repo.Directory, folder)
	if err = os.MkdirAll(directory, 0o755); err != nil {
		return State{}, err
	}
	prompt := ""
	if firstMessage {
		prompt = deckContract(folder)
	}
	state, err := s.createSessionLocked(p.ID, repo.ID, agent, name, prompt, false, nil, "", "", profileID, "", "", "", true, chatOrCLI(agent))
	if err != nil {
		os.RemoveAll(directory)
		return State{}, err
	}
	sess := p.Sessions[len(p.Sessions)-1]
	sess.Deck = folder
	if err = s.saveLocked(); err != nil {
		sess.Deck = ""
		return state, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// DeckSlides reads a deck's written slides in the order the deck view shows them, skipping
// the empty files that stand for slides the agent has not written yet.
func (s *Store) DeckSlides(id string) (name string, slides []string, err error) {
	s.mu.Lock()
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		s.mu.Unlock()
		return "", nil, err
	}
	name, deck, repository, worktree := sess.Name, sess.Deck, repo.Directory, sess.WorktreeDirectory
	s.mu.Unlock()
	if deck == "" {
		return "", nil, errors.New("This session is not a deck.")
	}
	root, err := sessionFolder(repository, worktree)
	if err != nil {
		return "", nil, err
	}
	folder, err := readSessionFiles(root, deck)
	if err != nil {
		return "", nil, err
	}
	var files []string
	for _, entry := range folder.Entries {
		if !entry.Directory && slideName(entry.Name) {
			files = append(files, entry.Name)
		}
	}
	sort.Slice(files, func(i, j int) bool { return slideBefore(files[i], files[j]) })
	for _, file := range files {
		slide, err := readSessionFiles(root, deck+"/"+file)
		if err != nil {
			return "", nil, err
		}
		if slide.Message != "" {
			return "", nil, fmt.Errorf("%s: %s", file, slide.Message)
		}
		if strings.TrimSpace(slide.Content) != "" {
			slides = append(slides, slide.Content)
		}
	}
	return name, slides, nil
}

func slideName(name string) bool {
	extension := strings.ToLower(filepath.Ext(name))
	return extension == ".html" || extension == ".htm"
}

// WriteDeckSlide saves a slide the user edited in the deck view. It only replaces an existing
// slide file in the deck's folder.
func (s *Store) WriteDeckSlide(id, name, content string) error {
	s.mu.Lock()
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	deck, repository, worktree := sess.Deck, repo.Directory, sess.WorktreeDirectory
	s.mu.Unlock()
	if deck == "" {
		return errors.New("This session is not a deck.")
	}
	if name != filepath.Base(name) || !slideName(name) {
		return errors.New("Invalid slide.")
	}
	if len(content) > 256*1024 {
		return errors.New("The slide is too large to save (256 KB limit).")
	}
	root, err := sessionFolder(repository, worktree)
	if err != nil {
		return err
	}
	// os.Root keeps the write inside the session folder, as reading does.
	folder, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer folder.Close()
	f, err := folder.OpenFile(filepath.Join(deck, name), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	if _, err = f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReorderDeck renames the deck's slides so they sort in the given order, keeping each name after
// its number, and returns the new names. names must list every slide exactly once.
func (s *Store) ReorderDeck(id string, names []string) ([]string, error) {
	s.mu.Lock()
	_, sess, repo, err := s.sessionRepositoryLocked(id)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	deck, repository, worktree := sess.Deck, repo.Directory, sess.WorktreeDirectory
	s.mu.Unlock()
	if deck == "" {
		return nil, errors.New("This session is not a deck.")
	}
	root, err := sessionFolder(repository, worktree)
	if err != nil {
		return nil, err
	}
	folder, err := readSessionFiles(root, deck)
	if err != nil {
		return nil, err
	}
	slides := map[string]bool{}
	for _, entry := range folder.Entries {
		if !entry.Directory && slideName(entry.Name) {
			slides[entry.Name] = true
		}
	}
	for _, name := range names {
		if !slides[name] {
			return nil, errors.New("The slides changed. Try again.")
		}
		delete(slides, name)
	}
	if len(slides) > 0 {
		return nil, errors.New("The slides changed. Try again.")
	}
	renamed := make([]string, len(names))
	width := max(2, len(fmt.Sprint(len(names))))
	for i, name := range names {
		renamed[i] = fmt.Sprintf("%0*d-%s", width, i+1, strings.TrimLeft(strings.TrimLeft(name, "0123456789"), "-_ "))
	}
	dir, err := os.OpenRoot(filepath.Join(root, deck))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	// Two passes, so a new name never replaces a slide that has not moved yet.
	for i, name := range names {
		if err = dir.Rename(name, fmt.Sprintf(".orchestra-reorder-%d", i)); err != nil {
			return nil, err
		}
	}
	for i := range names {
		if err = dir.Rename(fmt.Sprintf(".orchestra-reorder-%d", i), renamed[i]); err != nil {
			return nil, err
		}
	}
	return renamed, nil
}

// slideBefore orders names like the deck view: leading numbers by value, then by name.
func slideBefore(a, b string) bool {
	number := func(name string) (int, bool) {
		n, digits := 0, 0
		for digits < len(name) && name[digits] >= '0' && name[digits] <= '9' && digits < 9 {
			n = n*10 + int(name[digits]-'0')
			digits++
		}
		return n, digits > 0
	}
	x, xok := number(a)
	y, yok := number(b)
	if xok && yok && x != y {
		return x < y
	}
	return strings.ToLower(a) < strings.ToLower(b)
}
