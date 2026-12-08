package core

import (
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
)

// File paths, rather than temporary server addresses, are saved in Browser entries.
// Native views only load HTTP(S); this loopback server grants a random URL to the
// document's directory and uses os.Root to keep relative assets inside it.
type browserFileServer struct {
	server *http.Server
	origin string
	roots  map[string]*os.Root // token -> directory grant; protected by Store.mu
}

func browserFilePath(address string) (string, bool) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Opaque != "" {
		return "", false
	}
	path := filepath.FromSlash(u.Path)
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return "", false
	}
	ext := strings.ToLower(filepath.Ext(path))
	return path, ext == ".html" || ext == ".htm"
}

// BrowserLocalFile returns the HTML file a browser's file:// address names, when it exists.
func BrowserLocalFile(address string) (string, error) {
	path, ok := browserFilePath(address)
	if !ok {
		return "", errors.New("Only web pages and local HTML files can be opened.")
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return "", errors.New("This HTML file no longer exists.")
	}
	return path, nil
}

func browserFileAddress(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

func normalizeBrowserFile(input string) (string, error) {
	path, fragment := input, ""
	if strings.HasPrefix(input, "file:") {
		var ok bool
		path, ok = browserFilePath(input)
		if !ok {
			return "", errors.New("Open an http(s) address or a local HTML file.")
		}
		u, _ := url.Parse(input)
		fragment = u.Fragment
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	address := browserFileAddress(path)
	if _, ok := browserFilePath(address); !ok {
		return "", errors.New("Open an http(s) address or a local HTML file.")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("Choose a regular HTML file.")
	}
	u, _ := url.Parse(address)
	u.Fragment = fragment
	return u.String(), nil
}

func browserAgentNote(sess *Session) string {
	if sess.Host != "" || (runtime.GOOS != "darwin" && runtime.GOOS != "linux") {
		return ""
	}
	return "You are running inside Orchestra. To show the user a local dev server or an HTML file you generated, use Orchestra's built-in browser: `orchestra browser open <url-or-html-path>`. Read `orchestra guide` for details. This opens a page for the user; it does not give you browser inspection or automation tools.\n\n"
}

func (s *Store) openSessionBrowserLocked(p *Workspace, req WireRequest) (*Browser, error) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return nil, errors.New("The built-in browser is available on macOS and Linux.")
	}
	_, sess, err := s.sessionLocked(req.Source)
	if err != nil {
		return nil, err
	}
	if sess.Host != "" {
		return nil, errors.New("Opening pages from remote sessions is not supported yet.")
	}
	input := req.Target
	if req.Path != "" {
		input = req.Path
	}
	address, err := NormalizeBrowserURL(input)
	if err != nil {
		return nil, err
	}
	if path, local := browserFilePath(address); local {
		root := sess.effectiveWorktree()
		if root == "" {
			for _, repo := range p.Repositories {
				if repo.ID == sess.RepositoryID {
					root = repo.Directory
				}
			}
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil || !filepath.IsLocal(rel) {
			return nil, errors.New("Open an HTML file inside this session's checkout.")
		}
	}
	for _, b := range p.Browsers {
		if b.URL == address {
			s.selectBrowserLocked(p, b)
			err := s.saveLocked()
			s.changedLocked()
			return b, err
		}
	}
	b := &Browser{ID: uuid.NewString(), URL: address}
	p.Browsers = append(p.Browsers, b)
	s.selectBrowserLocked(p, b)
	err = s.saveLocked()
	s.changedLocked()
	return b, err
}

func (s *Store) serveBrowserFileLocked(address string) (string, error) {
	path, local := browserFilePath(address)
	if !local {
		return address, nil
	}
	if s.shuttingDown {
		return "", errors.New("Orchestra is shutting down.")
	}
	if s.browserFiles == nil {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return "", err
		}
		server := &http.Server{Handler: http.HandlerFunc(s.serveBrowserFile), ReadHeaderTimeout: 5 * time.Second}
		s.browserFiles = &browserFileServer{server: server, origin: "http://" + listener.Addr().String(), roots: map[string]*os.Root{}}
		go func() { _ = server.Serve(listener) }()
	}
	root := filepath.Dir(path)
	token := ""
	for key, directory := range s.browserFiles.roots {
		if directory.Name() == root {
			token = key
			break
		}
	}
	if token == "" {
		directory, err := os.OpenRoot(root)
		if err != nil {
			return "", err
		}
		token = uuid.NewString()
		s.browserFiles.roots[token] = directory
	}
	u, _ := url.Parse(address)
	return s.browserFiles.origin + "/" + token + "/" + url.PathEscape(filepath.Base(path)) + fragmentSuffix(u), nil
}

func fragmentSuffix(u *url.URL) string {
	if u.Fragment == "" {
		return ""
	}
	return "#" + u.EscapedFragment()
}

// BrowserDisplayURL hides temporary capability URLs from the toolbar and saved state.
func (s *Store) BrowserDisplayURL(address string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.browserDisplayURLLocked(address)
}

func (s *Store) browserDisplayURLLocked(address string) string {
	if s.browserFiles == nil || !strings.HasPrefix(address, s.browserFiles.origin+"/") {
		return address
	}
	u, err := url.Parse(address)
	if err != nil {
		return address
	}
	token, name, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	root := s.browserFiles.roots[token]
	if root == nil || !fs.ValidPath(name) {
		return address
	}
	path := filepath.Join(root.Name(), filepath.FromSlash(name))
	file := browserFileAddress(path)
	if _, ok := browserFilePath(file); !ok {
		return address
	}
	return file + fragmentSuffix(u)
}

func (s *Store) serveBrowserFile(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	files := s.browserFiles
	token, name, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	root := files.roots[token]
	origin := files.origin
	s.mu.Unlock()
	if r.Host != strings.TrimPrefix(origin, "http://") || root == nil || !fs.ValidPath(name) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		http.NotFound(w, r)
		return
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			http.NotFound(w, r)
			return
		}
	}
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-same-origin")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}
