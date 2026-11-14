package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// deckGuide is written to each new deck folder so every agent, including ones that cannot take
// an initial prompt, can read how Orchestra renders the slides.
const deckGuide = `# %s

Orchestra shows this folder as a slide deck beside the agent's terminal and reloads it while
files change.

- Write each slide as its own complete HTML document named with a two-digit order prefix:
  ` + "`01-title.html`, `02-agenda.html`" + `, and so on. Slides appear sorted by file name, so
  rename files to reorder them and delete a file to remove its slide.
- Design every slide for a fixed 1920×1080 canvas with
  ` + "`html, body { margin: 0; width: 1920px; height: 1080px; overflow: hidden; }`" + `.
  Orchestra scales slides to fit.
- Keep each slide self-contained: inline CSS, inline SVG and data: URLs for images. Slides
  cannot load other files from this folder, run scripts or load web fonts, so use system font
  stacks. Each file must stay under 256 KB.
- Keep one visual system across the deck: the same colors, type scale and margins on every
  slide.
- Build the deck in front of the user, one file at a time. Before writing a new slide, create
  its file empty: Orchestra shows an empty file as a placeholder for the slide being written.
  Then write that slide's content, and only then move on to the next slide. Edit a slide's
  file in place when it changes.
- The user can edit, move and resize slide text directly in Orchestra, which saves inline
  style attributes such as translate and width. Read a slide's file again before
  changing it, and keep those styles unless asked to change them. An element with
  visibility: hidden was deleted by the user and keeps its space so nothing else moves;
  leave it hidden.
- The user can reorder slides in Orchestra, which renames their files. List the folder again
  before relying on a slide's file name.
- For a whole deck, first write every slide as a quick draft with its title and key points,
  then refine the slides in order.
`

// CreateDeck starts an agent session that builds a slide deck in a new decks/ folder of the
// repository. The agent writes the slides; Orchestra only reads them.
func (s *Store) CreateDeck(workspaceID, repositoryID, agent, name, topic, profileID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if agent == terminalAgent {
		return State{}, errors.New("Choose an agent to build the deck.")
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
	folder := "decks/" + slug
	for n := 2; ; n++ {
		if _, err := os.Stat(filepath.Join(repo.Directory, folder)); errors.Is(err, os.ErrNotExist) {
			break
		}
		folder = fmt.Sprintf("decks/%s-%d", slug, n)
	}
	directory := filepath.Join(repo.Directory, folder)
	if err = os.MkdirAll(directory, 0o755); err != nil {
		return State{}, err
	}
	if err = os.WriteFile(filepath.Join(directory, "DECK.md"), []byte(fmt.Sprintf(deckGuide, name)), 0o644); err != nil {
		return State{}, err
	}
	prompt := ""
	if spec := agentSpecs[agent]; spec == nil || !spec.NoInitialPrompt {
		prompt = deckPrompt(folder, topic)
	}
	state, err := s.createSessionLocked(p.ID, repo.ID, agent, name, prompt, false, nil, "", "", profileID, "", "", "", true)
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

func deckPrompt(folder, topic string) string {
	prompt := fmt.Sprintf("We are building a slide deck together in %s. Read %s/DECK.md and follow its slide format and workflow; Orchestra shows each slide beside this terminal as soon as you write its file.", folder, folder)
	if topic = strings.TrimSpace(topic); topic != "" {
		return prompt + " The deck: " + topic
	}
	return prompt + " Ask me what the deck is about and who it is for before writing slides."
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
