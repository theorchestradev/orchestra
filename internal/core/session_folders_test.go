//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSessionFoldersPreserveSessionsAndPersist(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	first := sessionFixture(t, s, p, "claude")
	second := sessionFixture(t, s, p, "codex")
	state, err := s.CreateSessionFolder(p.ID, "  Research  ")
	if err != nil {
		t.Fatal(err)
	}
	folderID := state.Workspaces[0].Folders[0].ID
	if _, err := s.SetSessionFolder(first.ID, folderID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RenameSessionFolder(folderID, "Long folder name for research"); err != nil {
		t.Fatal(err)
	}
	state, err = s.ToggleSessionFolder(folderID)
	if err != nil || !state.Workspaces[0].Folders[0].Collapsed {
		t.Fatal("folder did not collapse", err)
	}
	// Snapshots must not alias mutable folder metadata.
	state.Workspaces[0].Folders[0].Name = "mutated snapshot"
	if s.Snapshot().Workspaces[0].Folders[0].Name == "mutated snapshot" {
		t.Fatal("snapshot aliases folder")
	}
	restored, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Shutdown()
	loaded := restored.Snapshot().Workspaces[0]
	if len(loaded.Folders) != 1 || loaded.Folders[0].ID != folderID || !loaded.Folders[0].Collapsed || loaded.Sessions[0].FolderID != folderID {
		t.Fatal("folder metadata was not persisted")
	}
	if _, err := s.Select(p.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if s.Snapshot().Workspaces[0].Folders[0].Collapsed {
		t.Fatal("selecting a member did not reveal it")
	}
	if _, err := s.SetSessionFolder(second.ID, folderID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSessionFolder(second.ID, ""); err != nil {
		t.Fatal(err)
	}
	state, err = s.DeleteSessionFolder(folderID)
	if err != nil {
		t.Fatal(err)
	}
	remaining := state.Workspaces[0]
	if len(remaining.Folders) != 0 || len(remaining.Sessions) != 2 || remaining.Sessions[0].ID != first.ID || remaining.Sessions[1].ID != second.ID {
		t.Fatal("deleting a folder changed its sessions")
	}
	for _, session := range remaining.Sessions {
		if session.FolderID != "" {
			t.Fatal("deleted folder still referenced")
		}
	}
}

func TestSessionFolderValidationAndFailedSave(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	other := workspaceFixture(t, s)
	sess := sessionFixture(t, s, p, "claude")
	if _, err := s.CreateSessionFolder(p.ID, "   "); err == nil {
		t.Fatal("accepted blank name")
	}
	state, err := s.CreateSessionFolder(p.ID, "Folder")
	if err != nil {
		t.Fatal(err)
	}
	folderID := state.Workspaces[0].Folders[0].ID
	foreign, err := s.CreateSessionFolder(other.ID, "Other folder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetSessionFolder(sess.ID, foreign.Workspaces[1].Folders[0].ID); err == nil {
		t.Fatal("accepted another workspace's folder")
	}
	if _, err := s.SetSessionFolder(sess.ID, "missing"); err == nil {
		t.Fatal("accepted missing folder")
	}
	if _, err := s.RenameSessionFolder(folderID, ""); err == nil {
		t.Fatal("accepted blank rename")
	}
	if _, err := s.SetSessionFolder(sess.ID, folderID); err != nil {
		t.Fatal(err)
	}
	// A file as parent reliably fails saving, including when tests run as root.
	block := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(block, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	previousPath := s.path
	s.path = filepath.Join(block, "state.json")
	t.Cleanup(func() { s.path = previousPath })
	if _, err := s.DeleteSessionFolder(folderID); err == nil {
		t.Fatal("deletion succeeded without persisting")
	}
	if _, err := s.RenameSessionFolder(folderID, "Changed"); err == nil {
		t.Fatal("rename succeeded without persisting")
	}
	if _, err := s.SetSessionFolder(sess.ID, ""); err == nil {
		t.Fatal("move succeeded without persisting")
	}
	if _, err := s.ToggleSessionFolder(folderID); err == nil {
		t.Fatal("toggle succeeded without persisting")
	}
	if _, err := s.CreateSessionFolder(p.ID, "Unsaved"); err == nil {
		t.Fatal("creation succeeded without persisting")
	}
	after := s.Snapshot().Workspaces[0]
	if len(after.Folders) != 1 || after.Folders[0].Name != "Folder" || after.Folders[0].Collapsed || after.Sessions[0].FolderID != folderID {
		t.Fatal("failed persistence changed folder metadata")
	}
}

func TestSidebarOrderKeepsKnownItemsAndPersists(t *testing.T) {
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	first := sessionFixture(t, s, p, "claude")
	state, err := s.CreateSessionFolder(p.ID, "Research")
	if err != nil {
		t.Fatal(err)
	}
	folderID := state.Workspaces[0].Folders[0].ID
	_, browserID, err := s.CreateBrowser(p.ID, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	// The fixture has no Scratchpad, so its ID is dropped like unknown IDs and duplicates.
	state, err = s.SetSidebarOrder(p.ID, []string{folderID, "reviews", "missing", browserID, first.ID, "scratchpad", folderID, "github"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{folderID, "reviews", browserID, first.ID, "github"}
	if !slices.Equal(state.Workspaces[0].SidebarOrder, want) {
		t.Fatalf("order = %v, want %v", state.Workspaces[0].SidebarOrder, want)
	}
	restored, err := NewStore(s.path, s.executable, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Shutdown()
	if got := restored.Snapshot().Workspaces[0].SidebarOrder; !slices.Equal(got, want) {
		t.Fatalf("restored order = %v, want %v", got, want)
	}
	if _, err := s.SetSidebarOrder("missing", nil); err == nil {
		t.Fatal("ordered a missing workspace")
	}
}
