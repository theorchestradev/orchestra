//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateDeck(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	directory := p.Repositories[0].Directory
	if err := os.MkdirAll(filepath.Join(directory, "orchestra-outputs", "decks", "category-theory"), 0o755); err != nil {
		t.Fatal(err)
	}
	state, err := s.CreateDeck(p.ID, "", "claude", "Category Theory", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	if sess.InterfaceMode != "chat" {
		t.Fatalf("interface mode %q", sess.InterfaceMode)
	}
	if sess.Deck != "orchestra-outputs/decks/category-theory-2" || sess.WorktreeDirectory != "" {
		t.Fatalf("deck %q in worktree %q", sess.Deck, sess.WorktreeDirectory)
	}
	// Claude takes the contract as system instructions, so the user speaks first.
	if sess.InitialPrompt != "" {
		t.Fatalf("prompt %q", sess.InitialPrompt)
	}
	if entries, _ := os.ReadDir(filepath.Join(directory, sess.Deck)); len(entries) != 0 {
		t.Fatalf("the deck folder starts with %d files", len(entries))
	}
	if _, err := s.CreateDeck(p.ID, "", "claude", "  ", ""); err == nil {
		t.Fatal("a deck without a name was created")
	}
	if _, err := s.CreateDeck(p.ID, "", terminalAgent, "Shell", ""); err == nil {
		t.Fatal("a terminal deck was created")
	}
}

func TestDeckPreferencesStayInRange(t *testing.T) {
	p := normalizeGeneralPreferences(Preferences{})
	if p.DeckSplit != defaultDeckSplit || p.DeckRailWidth != defaultDeckRailWidth {
		t.Fatalf("defaults %v %v", p.DeckSplit, p.DeckRailWidth)
	}
	p = normalizeGeneralPreferences(Preferences{DeckSplit: 0.95, DeckRailWidth: 20})
	if p.DeckSplit != maxDeckSplit || p.DeckRailWidth != minDeckRailWidth {
		t.Fatalf("clamped %v %v", p.DeckSplit, p.DeckRailWidth)
	}
}

func TestDeckSlides(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDeck(p.ID, "", "claude", "Talk", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	folder := filepath.Join(p.Repositories[0].Directory, sess.Deck)
	for name, content := range map[string]string{"10-end.html": "end", "2-intro.html": "intro", "01-title.html": "title", "03-next.html": " \n", "notes.txt": "x"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	name, slides, err := s.DeckSlides(sess.ID)
	if err != nil || name != "Talk" || strings.Join(slides, ",") != "title,intro,end" {
		t.Fatalf("%q %q: %v", name, slides, err)
	}
	if _, _, err := s.DeckSlides(sessions[0].ID); err == nil && sessions[0].Deck == "" {
		t.Fatal("a session without a deck has slides")
	}
}

func TestWriteDeckSlide(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDeck(p.ID, "", "claude", "Talk", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	slide := filepath.Join(p.Repositories[0].Directory, sess.Deck, "01-title.html")
	if err := os.WriteFile(slide, []byte("<h1>Old title</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteDeckSlide(sess.ID, "01-title.html", "<h1>New</h1>"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(slide); string(data) != "<h1>New</h1>" {
		t.Fatalf("slide is %q", data)
	}
	for _, name := range []string{"../01-title.html", "DECK.md", "02-missing.html"} {
		if err := s.WriteDeckSlide(sess.ID, name, "x"); err == nil {
			t.Fatalf("%s was written", name)
		}
	}
}

func TestReorderDeck(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	state, err := s.CreateDeck(p.ID, "", "claude", "Talk", "")
	if err != nil {
		t.Fatal(err)
	}
	sessions := state.Workspaces[len(state.Workspaces)-1].Sessions
	sess := sessions[len(sessions)-1]
	folder := filepath.Join(p.Repositories[0].Directory, sess.Deck)
	for name, content := range map[string]string{"01-title.html": "title", "02-agenda.html": "agenda", "outro.html": "outro"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	renamed, err := s.ReorderDeck(sess.ID, []string{"02-agenda.html", "outro.html", "01-title.html"})
	if err != nil || strings.Join(renamed, ",") != "01-agenda.html,02-outro.html,03-title.html" {
		t.Fatalf("%v: %v", renamed, err)
	}
	if _, slides, err := s.DeckSlides(sess.ID); err != nil || strings.Join(slides, ",") != "agenda,outro,title" {
		t.Fatalf("%v: %v", slides, err)
	}
	if _, err := s.ReorderDeck(sess.ID, []string{"01-agenda.html"}); err == nil {
		t.Fatal("a reorder that leaves out slides was accepted")
	}
	if _, err := s.ReorderDeck(sess.ID, []string{"../x.html", "02-outro.html", "03-title.html"}); err == nil {
		t.Fatal("a reorder with an unknown slide was accepted")
	}
}
