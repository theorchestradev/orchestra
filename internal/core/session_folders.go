package core

import (
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// SessionFolder groups sidebar sessions. It never owns a filesystem directory or process.
type SessionFolder struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

func (s *Store) sessionFolderLocked(id string) (*Workspace, *SessionFolder, error) {
	for _, p := range s.state.Workspaces {
		for _, folder := range p.Folders {
			if folder.ID == id {
				return p, folder, nil
			}
		}
	}
	return nil, nil, errors.New("Folder unavailable.")
}

func (s *Store) CreateSessionFolder(workspaceID, name string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return State{}, errors.New("Enter a folder name.")
	}
	previous := p.Folders
	previousExpanded := p.IsExpanded
	p.IsExpanded = true
	p.Folders = append(slices.Clone(previous), &SessionFolder{ID: uuid.NewString(), Name: name})
	if err := s.saveLocked(); err != nil {
		p.Folders = previous
		p.IsExpanded = previousExpanded
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

func (s *Store) RenameSessionFolder(id, name string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, folder, err := s.sessionFolderLocked(id)
	if err != nil {
		return State{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return State{}, errors.New("Enter a folder name.")
	}
	previous := folder.Name
	folder.Name = name
	if err := s.saveLocked(); err != nil {
		folder.Name = previous
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

func (s *Store) ToggleSessionFolder(id string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, folder, err := s.sessionFolderLocked(id)
	if err != nil {
		return State{}, err
	}
	folder.Collapsed = !folder.Collapsed
	if err := s.saveLocked(); err != nil {
		folder.Collapsed = !folder.Collapsed
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

func (s *Store) SetSessionFolder(sessionID, folderID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, sess, err := s.sessionLocked(sessionID)
	if err != nil {
		return State{}, err
	}
	var folder *SessionFolder
	if folderID != "" {
		owner, found, err := s.sessionFolderLocked(folderID)
		if err != nil || owner != p {
			return State{}, errors.New("Folder unavailable in this workspace.")
		}
		folder = found
	}
	previous, collapsed := sess.FolderID, false
	sess.FolderID = folderID
	if folder != nil {
		collapsed, folder.Collapsed = folder.Collapsed, false
	}
	if err := s.saveLocked(); err != nil {
		sess.FolderID = previous
		if folder != nil {
			folder.Collapsed = collapsed
		}
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// DeleteSessionFolder removes only the grouping; every session remains in the workspace.
func (s *Store) DeleteSessionFolder(id string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _, err := s.sessionFolderLocked(id)
	if err != nil {
		return State{}, err
	}
	previous := p.Folders
	p.Folders = slices.DeleteFunc(slices.Clone(previous), func(f *SessionFolder) bool { return f.ID == id })
	var members []*Session
	for _, sess := range p.Sessions {
		if sess.FolderID == id {
			members = append(members, sess)
			sess.FolderID = ""
		}
	}
	if err := s.saveLocked(); err != nil {
		p.Folders = previous
		for _, sess := range members {
			sess.FolderID = id
		}
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// SetSidebarOrder saves the order of a workspace's top-level sidebar items. Unknown IDs and
// duplicates are dropped, so a stale view cannot store items that no longer exist.
func (s *Store) SetSidebarOrder(workspaceID string, ids []string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	previous := p.SidebarOrder
	p.SidebarOrder = sidebarOrder(p, ids)
	if err := s.saveLocked(); err != nil {
		p.SidebarOrder = previous
		return State{}, err
	}
	s.changedLocked()
	return s.snapshotLocked(), nil
}

// sidebarOrder keeps the IDs that name one of the workspace's sidebar items, once each.
func sidebarOrder(p *Workspace, ids []string) []string {
	known := map[string]bool{"github": true, "reviews": true, "scratchpad": p.HasScratchpad}
	for _, folder := range p.Folders {
		known[folder.ID] = true
	}
	for _, sess := range p.Sessions {
		known[sess.ID] = true
	}
	for _, browser := range p.Browsers {
		known[browser.ID] = true
	}
	var order []string
	for _, id := range ids {
		if known[id] {
			order = append(order, id)
			known[id] = false
		}
	}
	return order
}
