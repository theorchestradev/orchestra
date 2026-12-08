//go:build !windows

package core

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserCLIAndFilePreview(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	dir := p.Repositories[0].Directory
	t.Chdir(dir)
	s.mu.Lock()
	env, err := s.collaboration.environmentLocked(sess.ID)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range env {
		t.Setenv(k, v)
	}
	open := func(target string) Browser {
		t.Helper()
		var out bytes.Buffer
		if err := runCLI([]string{"browser", "open", target}, &out); err != nil {
			t.Fatal(err)
		}
		var b Browser
		if err := json.Unmarshal(out.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	web := open("localhost:5173")
	if web.URL != "http://localhost:5173" || open("http://localhost:5173").ID != web.ID {
		t.Fatal("localhost normalization or reuse failed")
	}
	if got := s.Snapshot().Workspaces[0]; got.SelectedBrowserID != web.ID || len(got.Browsers) != 1 {
		t.Fatalf("browser was not selected in the source workspace: %+v", got)
	}
	for name, content := range map[string]string{
		"report #1.html": "<!doctype html><title>Generated report</title><script src='app.js'></script>",
		"app.js":         "document.body.textContent = 'ready'", ".secret": "secret",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	file := open("./report #1.html")
	if _, ok := browserFilePath(file.URL); !ok || open(file.URL).ID != file.ID {
		t.Fatalf("file was not saved by path or reused: %+v", file)
	}
	address, err := s.BrowserURL(file.ID)
	if err != nil {
		t.Fatal(err)
	}
	base := address[:strings.LastIndex(address, "/")+1]
	get := func(address string, status int, want string) {
		t.Helper()
		response, err := http.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		if response.StatusCode != status || !strings.Contains(string(body), want) {
			t.Fatalf("GET %s: %d %q", address, response.StatusCode, body)
		}
	}
	get(address, 200, "Generated report")
	get(base+"app.js", 200, "ready")
	get(base+".secret", 404, "")
	get(base+"%2e%2e/secret", 404, "")
	get(base, 404, "")
	outside := filepath.Join(t.TempDir(), "outside.html")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "escape.html")); err != nil {
		t.Fatal(err)
	}
	get(base+"escape.html", 404, "")
	request, _ := http.NewRequest("GET", address, nil)
	request.Host = "untrusted.example"
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatal("preview accepted an unrelated host")
	}
	if err := s.SetBrowserPage(file.ID, address+"#section", "Report"); err != nil {
		t.Fatal(err)
	}
	if display := s.BrowserDisplayURL(address + "#section"); display != file.URL+"#section" {
		t.Fatalf("temporary URL was not hidden: %s", display)
	}
	// Restore from the saved path, never the previous process's loopback address.
	other, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Shutdown()
	loaded, err := other.BrowserURL(file.ID)
	if err != nil || loaded == address || !strings.HasSuffix(loaded, "#section") {
		t.Fatalf("restored preview: %s %v", loaded, err)
	}
	get(loaded, 200, "Generated report")
	for _, args := range [][]string{
		{"browser", "open"}, {"browser", "open", "missing.html"},
		{"browser", "open", "app.js"}, {"browser", "open", "javascript:alert(1)"},
		{"browser", "open", outside}, {"browser", "open", "escape.html"},
		{"browser", "open", "localhost:3000", "--workspace", "other"},
	} {
		if err := runCLI(args, io.Discard); err == nil {
			t.Fatalf("accepted invalid open: %v", args)
		}
	}
	t.Setenv("ORCHESTRA_TOKEN", "invalid")
	if err := runCLI([]string{"browser", "open", "localhost:3000"}, io.Discard); err == nil {
		t.Fatal("browser open bypassed authentication")
	}
	// A native error/event URL must never leak a capability into saved state.
	state, _ := json.Marshal(s.Snapshot())
	if strings.Contains(string(state), base) {
		t.Fatal("saved a temporary preview URL")
	}
}

func TestBrowserInstructionsReachAgents(t *testing.T) {
	for _, spec := range agentOrder {
		if spec.SystemPrompt == nil {
			continue
		}
		agent := spec.ID
		modes := []string{"cli"}
		if spec.Chat != nil {
			modes = append(modes, "chat")
		}
		for _, mode := range modes {
			for _, resumed := range []bool{false, true} {
				sess := &Session{ID: "fixture", Agent: agent, InterfaceMode: mode, HasLaunched: resumed, AgentSessionID: "resume-id"}
				command, err := launchCommand(sess, t.TempDir())
				if err != nil || !strings.Contains(command, "orchestra browser open") || !strings.Contains(command, "orchestra guide") {
					t.Fatalf("%s %s resumed=%v: %s %v", agent, mode, resumed, command, err)
				}
			}
		}
	}
	// The saved address's syntax remains valid when the document is later deleted.
	address := browserFileAddress(filepath.Join(t.TempDir(), "removed.html"))
	if !validSavedBrowserURL(address) {
		t.Fatal("a missing preview would invalidate the workspace state")
	}
	for _, address := range []string{"file://host/tmp/page.html", "file:///tmp/page.js", "file:///tmp/page.html?query=1"} {
		if validSavedBrowserURL(address) {
			t.Fatalf("invalid file address accepted: %s", address)
		}
	}
	if note := browserAgentNote(&Session{Host: "remote"}); note != "" {
		t.Fatal("advertised local browsing to a remote session")
	}
}

// Authentication and workspace routing depend on the session, never the provider.
// No agent process or external service is started by these CLI calls.
func TestBrowserCLIWorksWithEveryAgent(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	other := workspaceFixture(t, s)
	otherSession := sessionFixture(t, s, other, terminalAgent)
	path := filepath.Join(p.Repositories[0].Directory, "preview.html")
	if err := os.WriteFile(path, []byte("<title>Shared preview</title>"), 0600); err != nil {
		t.Fatal(err)
	}
	agents := []string{terminalAgent}
	for _, spec := range agentOrder {
		agents = append(agents, spec.ID)
	}
	for _, agent := range agents {
		t.Run(agent, func(t *testing.T) {
			sess := sessionFixture(t, s, p, agent)
			s.mu.Lock()
			env, err := s.collaboration.environmentLocked(sess.ID)
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			for key, value := range env {
				t.Setenv(key, value)
			}
			for _, target := range []string{"localhost:5173", path} {
				if _, err := s.Select(other.ID, otherSession.ID); err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				if err := runCLI([]string{"browser", "open", target}, &out); err != nil {
					t.Fatal(err)
				}
				var b Browser
				if err := json.Unmarshal(out.Bytes(), &b); err != nil || b.ID == "" {
					t.Fatalf("invalid browser response: %s %v", out.String(), err)
				}
				state := s.Snapshot()
				if state.SelectedWorkspaceID != p.ID || state.Workspaces[0].SelectedBrowserID != b.ID || len(state.Workspaces[1].Browsers) != 0 {
					t.Fatal("opened outside the calling session's workspace")
				}
			}
		})
	}
}

func TestBrowserLocalFile(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "page.html")
	if err := os.WriteFile(page, []byte("<p>Hi</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	if path, err := BrowserLocalFile(browserFileAddress(page)); err != nil || path != page {
		t.Fatalf("path = %q, err = %v", path, err)
	}
	for _, address := range []string{browserFileAddress(filepath.Join(dir, "gone.html")), browserFileAddress(filepath.Join(dir, "notes.txt")), "file://host/page.html", "https://example.com"} {
		if _, err := BrowserLocalFile(address); err == nil {
			t.Errorf("%s: opened", address)
		}
	}
}
