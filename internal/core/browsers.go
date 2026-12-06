package core

import (
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Browser is a workspace Browser view. Store keeps only its entry, title and last address; the
// page itself lives in the app's native embedded webview and is not restored after quitting.
type Browser struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	URL   string `json:"url,omitempty"`
}

const maxBrowserTitle, maxBrowserURL = 300, 8192

// NormalizeBrowserURL turns what the user typed into an address the Browser view loads. A bare
// host or host:port is HTTP for local hosts and HTTPS otherwise. Local HTML paths
// are saved as file URLs and served over loopback when the native view opens them.
func NormalizeBrowserURL(input string) (string, error) {
	input = strings.TrimSpace(input)
	if len(input) > maxBrowserURL {
		return "", errors.New("The web address is too long.")
	}
	if input == "" {
		return "", errors.New("Enter a web address.")
	}
	if filepath.IsAbs(input) || strings.HasPrefix(input, "file:") {
		return normalizeBrowserFile(input)
	}
	if strings.ContainsAny(input, " \t\r\n") {
		return "", errors.New("Enter a web address, such as localhost:3000 or example.com.")
	}
	if scheme, _, ok := strings.Cut(input, "://"); ok {
		switch strings.ToLower(scheme) {
		case "http", "https":
		default:
			return "", errors.New("Browser views open only http and https addresses. Open other addresses in an external app.")
		}
	} else if i := strings.IndexByte(input, ':'); i > 0 && !isHostPort(input) {
		// mailto:, file:, javascript: and similar schemes without "//".
		return "", errors.New("Browser views open only http and https addresses. Open other addresses in an external app.")
	} else {
		host := input
		if end := strings.IndexAny(host, "/?#"); end >= 0 {
			host = host[:end]
		}
		scheme := "https://"
		if localHost(host) {
			scheme = "http://"
		}
		input = scheme + input
	}
	u, err := url.Parse(input)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("Enter a valid web address, such as localhost:3000 or example.com.")
	}
	if port := u.Port(); port != "" && !validPort(port) {
		return "", errors.New("Enter a port between 1 and 65535.")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	if len(u.String()) > maxBrowserURL {
		return "", errors.New("The web address is too long.")
	}
	return u.String(), nil
}

// isHostPort reports whether a scheme-less input starts with host:port, such as localhost:3000.
func isHostPort(input string) bool {
	host := input
	if end := strings.IndexAny(host, "/?#"); end >= 0 {
		host = host[:end]
	}
	if strings.HasPrefix(host, "[") {
		return strings.Contains(host, "]")
	}
	_, port, err := net.SplitHostPort(host)
	return err == nil && validPort(port)
}

func validPort(port string) bool {
	if port == "" || len(port) > 5 || strings.Trim(port, "0123456789") != "" {
		return false
	}
	n := 0
	for _, r := range port {
		n = n*10 + int(r-'0')
	}
	return n >= 1 && n <= 65535
}

// localHost reports whether a host[:port] names this computer or a private network address,
// which development servers serve over plain HTTP.
func localHost(hostPort string) bool {
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".test") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast())
}

// Saved file addresses are checked without touching disk: a deleted document must
// not make the rest of the workspace state unreadable.
func validSavedBrowserURL(value string) bool {
	if _, ok := browserFilePath(value); ok {
		return len(value) <= maxBrowserURL
	}
	if value == "" {
		return true
	}
	u, err := url.Parse(value)
	return err == nil && len(value) <= maxBrowserURL && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (s *Store) browserLocked(id string) (*Workspace, *Browser, error) {
	for _, p := range s.state.Workspaces {
		for _, b := range p.Browsers {
			if b.ID == id {
				return p, b, nil
			}
		}
	}
	return nil, nil, errors.New("Browser view unavailable.")
}

// CreateBrowser adds a Browser view to the workspace and selects it. An empty address opens an
// empty view whose address field takes focus.
func (s *Store) CreateBrowser(workspaceID, address string) (State, string, error) {
	if address != "" {
		normalized, err := NormalizeBrowserURL(address)
		if err != nil {
			return State{}, "", err
		}
		address = normalized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, "", err
	}
	b := &Browser{ID: uuid.NewString(), URL: address}
	p.Browsers = append(p.Browsers, b)
	s.selectBrowserLocked(p, b)
	err = s.saveLocked()
	s.changedLocked()
	return s.snapshotLocked(), b.ID, err
}

func (s *Store) selectBrowserLocked(p *Workspace, b *Browser) {
	s.state.SelectedWorkspaceID = p.ID
	p.SelectedBrowserID = b.ID
	p.ShowsBoard, p.ShowsGitHub, p.ShowsReviews, p.ShowsScratchpad = false, false, false, false
	p.IsExpanded = true
}

// CloseBrowser removes a Browser view. The view after it, else the one before it, else the
// workspace's selected session is shown when the closed view was selected.
func (s *Store) CloseBrowser(id string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _, err := s.browserLocked(id)
	if err != nil {
		return State{}, err
	}
	for i, b := range p.Browsers {
		if b.ID != id {
			continue
		}
		p.Browsers = append(p.Browsers[:i:i], p.Browsers[i+1:]...)
		if p.SelectedBrowserID == id {
			p.SelectedBrowserID = ""
			if len(p.Browsers) > 0 {
				p.SelectedBrowserID = p.Browsers[min(i, len(p.Browsers)-1)].ID
			}
		}
		break
	}
	err = s.saveLocked()
	s.changedLocked()
	return s.snapshotLocked(), err
}

// SetBrowserPage records the address and title the view shows, so they are restored after
// quitting. Temporary file-preview addresses are translated back to file paths.
func (s *Store) SetBrowserPage(id, address, title string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	address = s.browserDisplayURLLocked(address)
	_, b, err := s.browserLocked(id)
	if err != nil {
		return err
	}
	if !validSavedBrowserURL(address) || address == "" {
		address = b.URL
	}
	title = strings.TrimSpace(title)
	if r := []rune(title); len(r) > maxBrowserTitle {
		title = string(r[:maxBrowserTitle])
	}
	if b.URL == address && b.Title == title {
		return nil
	}
	b.URL, b.Title = address, title
	err = s.saveLocked()
	s.changedLocked()
	return err
}

// MoveBrowser moves a Browser view to index among its workspace's Browser views.
func (s *Store) MoveBrowser(id string, index int) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, b, err := s.browserLocked(id)
	if err != nil {
		return State{}, err
	}
	rest := make([]*Browser, 0, len(p.Browsers))
	for _, x := range p.Browsers {
		if x != b {
			rest = append(rest, x)
		}
	}
	index = max(0, min(index, len(rest)))
	p.Browsers = append(rest[:index:index], append([]*Browser{b}, rest[index:]...)...)
	err = s.saveLocked()
	s.changedLocked()
	return s.snapshotLocked(), err
}

// BrowserURL returns the address for the native view, serving local HTML on demand.
func (s *Store) BrowserURL(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, b, err := s.browserLocked(id)
	if err != nil {
		return "", err
	}
	return s.serveBrowserFileLocked(b.URL)
}

// BrowserIDs lists every saved Browser view, for cleaning up native views whose entry is gone.
func (s *Store) BrowserIDs() map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := map[string]bool{}
	for _, p := range s.state.Workspaces {
		for _, b := range p.Browsers {
			ids[b.ID] = true
		}
	}
	return ids
}
