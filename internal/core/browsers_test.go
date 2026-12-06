//go:build !windows

package core

import (
	"strings"
	"testing"
)

func TestNormalizeBrowserURL(t *testing.T) {
	for input, want := range map[string]string{
		"localhost:3000":              "http://localhost:3000",
		"localhost":                   "http://localhost",
		" 127.0.0.1:8080/path?q=1 ":   "http://127.0.0.1:8080/path?q=1",
		"192.168.1.20:5173":           "http://192.168.1.20:5173",
		"[::1]:4000":                  "http://[::1]:4000",
		"app.localhost:3000":          "http://app.localhost:3000",
		"example.com":                 "https://example.com",
		"example.com:8443/a#b":        "https://example.com:8443/a#b",
		"HTTP://Example.com":          "http://Example.com",
		"https://example.com/x?y=1":   "https://example.com/x?y=1",
		"http://localhost:3000/hello": "http://localhost:3000/hello",
	} {
		got, err := NormalizeBrowserURL(input)
		if err != nil || got != want {
			t.Errorf("NormalizeBrowserURL(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "   ", "file:///etc/passwd", "javascript:alert(1)", "mailto:a@b.c", "wails://wails/", "ftp://example.com", "two words", "http://", "localhost:70000", "localhost:0"} {
		if got, err := NormalizeBrowserURL(input); err == nil {
			t.Errorf("NormalizeBrowserURL(%q) = %q, want an error", input, got)
		}
	}
}

func TestBrowserViewsPersistAndSelect(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	state, first, err := s.CreateBrowser(p.ID, "localhost:5173")
	if err != nil {
		t.Fatal(err)
	}
	if w := state.Workspaces[0]; w.SelectedBrowserID != first || w.Browsers[0].URL != "http://localhost:5173" {
		t.Fatalf("created view not selected: %+v", w)
	}
	_, second, err := s.CreateBrowser(p.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetBrowserPage(first, "http://localhost:5173/about", "About"); err != nil {
		t.Fatal(err)
	}
	// Unsupported addresses never replace the saved one.
	if err := s.SetBrowserPage(first, "file:///etc/hosts", "Hosts"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Select(p.ID, sess.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Workspaces[0]; got.SelectedBrowserID != "" || got.SelectedSessionID != sess.ID {
		t.Fatalf("selecting a session kept the Browser view: %+v", got)
	}
	if _, err := s.Select(p.ID, second); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MoveBrowser(second, 0); err != nil {
		t.Fatal(err)
	}
	other, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Shutdown()
	restored := other.Snapshot().Workspaces[0]
	if len(restored.Browsers) != 2 || restored.Browsers[0].ID != second || restored.SelectedBrowserID != second {
		t.Fatalf("restore lost Browser views or order: %+v", restored)
	}
	if b := restored.Browsers[1]; b.URL != "http://localhost:5173/about" || b.Title != "Hosts" {
		t.Fatalf("restore lost the last address: %+v", b)
	}
	state, err = s.CloseBrowser(second)
	if err != nil {
		t.Fatal(err)
	}
	if w := state.Workspaces[0]; len(w.Browsers) != 1 || w.SelectedBrowserID != first {
		t.Fatalf("closing the selected view did not select its neighbour: %+v", w)
	}
	state, _ = s.CloseBrowser(first)
	if w := state.Workspaces[0]; len(w.Browsers) != 0 || w.SelectedBrowserID != "" {
		t.Fatalf("closing the last view left a selection: %+v", w)
	}
	if _, err := s.Select(p.ID, first); err == nil {
		t.Fatal("selected a closed Browser view")
	}
}

func TestBrowserViewRejectsUnsupportedAddress(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	if _, _, err := s.CreateBrowser(p.ID, "file:///etc/passwd"); err == nil || !strings.Contains(err.Error(), "http") {
		t.Fatalf("CreateBrowser accepted a file address: %v", err)
	}
	if len(s.Snapshot().Workspaces[0].Browsers) != 0 {
		t.Fatal("rejected address created a view")
	}
}

func TestValidateStateRejectsInvalidBrowserViews(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	_, id, err := s.CreateBrowser(p.ID, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Workspace){
		"scheme":    func(w *Workspace) { w.Browsers[0].URL = "file:///etc/passwd" },
		"id":        func(w *Workspace) { w.Browsers[0].ID = "nope" },
		"duplicate": func(w *Workspace) { w.Browsers = append(w.Browsers, &Browser{ID: id}) },
		"selection": func(w *Workspace) { w.SelectedBrowserID = "6f1c4d5e-0000-4000-8000-000000000000" },
	} {
		state := s.Snapshot()
		state.Runs = nil
		for _, w := range state.Workspaces {
			w.Sources = nil
		}
		change(state.Workspaces[0])
		if validateState(state) == nil {
			t.Errorf("%s: invalid Browser view accepted", name)
		}
	}
}
