package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Jira Cloud sources read the issues of one project, optionally narrowed by a JQL filter.
// The connection is per workspace: the site, the account's email and an API token, which
// the app keeps in the system keychain. Jira is read-only in Orchestra.

type JiraSource struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Site       string `json:"site"` // The host, such as example.atlassian.net.
	ProjectKey string `json:"projectKey"`
	// JQL narrows the project's issues, such as "assignee = currentUser()".
	JQL          string `json:"jql,omitempty"`
	RepositoryID string `json:"repositoryID,omitempty"`
}

// JiraConnection is what the keychain holds for a workspace.
type JiraConnection struct {
	Site  string `json:"site"`
	Email string `json:"email"`
	Token string `json:"token"`
}

type JiraAccount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Site  string `json:"site"`
	Email string `json:"email"`
}

type JiraClient struct {
	JiraConnection
	HTTP *http.Client
	// Endpoint replaces https://<site> in tests.
	Endpoint string
}

const (
	maxJiraIssues  = 1000
	maxJiraJQLSize = 2000
)

var (
	jiraSitePattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}\.atlassian\.net$`)
	jiraProjectPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,254}$`)
	jiraOrderBy        = regexp.MustCompile(`(?i)\border\s+by\b`)
)

// NormalizeJiraSite accepts a site address with or without https:// and a path.
func NormalizeJiraSite(input string) (string, error) {
	site := strings.ToLower(strings.TrimSpace(input))
	site = strings.TrimPrefix(strings.TrimPrefix(site, "https://"), "http://")
	if i := strings.IndexAny(site, "/?#"); i >= 0 {
		site = site[:i]
	}
	if !strings.Contains(site, ".") && site != "" {
		site += ".atlassian.net"
	}
	if !jiraSitePattern.MatchString(site) {
		return "", errors.New("Enter your Jira Cloud site, such as example.atlassian.net.")
	}
	return site, nil
}

var errJiraAuth = errors.New("Jira authentication failed. Reconnect in Edit Workspace → Work Items.")

// request sends one Jira REST call. Never return response bodies or transport errors, which
// may echo credentials; JQL errors are the exception, as Jira explains them in its own words.
func (c JiraClient) request(ctx context.Context, method, path string, body any, result any) error {
	if c.Token == "" || c.Email == "" || c.Site == "" {
		return errors.New("Connect Jira in Edit Workspace → Work Items.")
	}
	base := c.Endpoint
	if base == "" {
		if !jiraSitePattern.MatchString(c.Site) {
			return errors.New("Invalid Jira site.")
		}
		base = "https://" + c.Site
	}
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return errors.New("Invalid Jira request.")
		}
		reader = bytes.NewReader(data)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return errors.New("Invalid Jira site.")
	}
	req.SetBasicAuth(c.Email, c.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	// Do not forward the token to redirects.
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safeClient.Do(req)
	if err != nil {
		return errors.New("Could not reach Jira. Check the site and try again.")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errJiraAuth
	case resp.StatusCode == http.StatusForbidden:
		return errors.New("Jira refused access. Check that your account can browse this project.")
	case resp.StatusCode == http.StatusNotFound:
		return errors.New("Jira could not find this item. Check access to the project.")
	case resp.StatusCode == http.StatusTooManyRequests:
		return errors.New("Jira rate limit reached. Wait before refreshing.")
	case resp.StatusCode == http.StatusBadRequest:
		var problem struct {
			ErrorMessages []string `json:"errorMessages"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&problem) == nil && len(problem.ErrorMessages) > 0 && strings.HasPrefix(path, "/rest/api/3/search") {
			message := problem.ErrorMessages[0]
			if len(message) > 300 {
				message = message[:300] + "…"
			}
			return errors.New("Jira rejected the JQL filter: " + message)
		}
		return errors.New("Jira could not complete the request.")
	case resp.StatusCode/100 == 3:
		// Atlassian redirects unknown or renamed sites to its login page.
		return errors.New("Jira did not answer at this site. Check the site address.")
	case resp.StatusCode != http.StatusOK:
		return errors.New("Jira request failed. Try again later.")
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(result) != nil {
		return errors.New("Invalid Jira response.")
	}
	return nil
}

type jiraUser struct {
	AccountID   string            `json:"accountId"`
	DisplayName string            `json:"displayName"`
	Email       string            `json:"emailAddress"`
	AvatarURLs  map[string]string `json:"avatarUrls"`
}

func (u *jiraUser) person() *Person {
	if u == nil || u.AccountID == "" {
		return nil
	}
	return &Person{ID: u.AccountID, Login: u.DisplayName, AvatarURL: u.AvatarURLs["48x48"]}
}

// Account confirms the connection and names the signed-in user.
func (c JiraClient) Account(ctx context.Context) (JiraAccount, error) {
	var user jiraUser
	if err := c.request(ctx, http.MethodGet, "/rest/api/3/myself", nil, &user); err != nil {
		return JiraAccount{}, err
	}
	if user.AccountID == "" {
		return JiraAccount{}, errors.New("Invalid Jira account response.")
	}
	return JiraAccount{ID: user.AccountID, Name: user.DisplayName, Site: c.Site, Email: c.Email}, nil
}

// JiraProject is a project the account can browse; ID is its key.
type JiraProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (c JiraClient) Projects(ctx context.Context) ([]JiraProject, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	projects := []JiraProject{}
	for start := 0; ; {
		var page struct {
			Values []struct {
				Key  string `json:"key"`
				Name string `json:"name"`
			} `json:"values"`
			IsLast bool `json:"isLast"`
		}
		if err := c.request(ctx, http.MethodGet, "/rest/api/3/project/search?orderBy=name&maxResults=100&startAt="+strconv.Itoa(start), nil, &page); err != nil {
			return nil, err
		}
		for _, p := range page.Values {
			projects = append(projects, JiraProject{ID: p.Key, Name: p.Name})
		}
		if page.IsLast || len(page.Values) == 0 || len(projects) >= 5000 {
			return projects, nil
		}
		start += len(page.Values)
	}
}

type jiraIssue struct {
	ID     string `json:"id"`
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name     string `json:"name"`
			Category struct {
				Key string `json:"key"` // "new", "indeterminate" or "done".
			} `json:"statusCategory"`
		} `json:"status"`
		Assignee    *jiraUser       `json:"assignee"`
		Reporter    *jiraUser       `json:"reporter"`
		Labels      []string        `json:"labels"`
		Created     string          `json:"created"`
		Updated     string          `json:"updated"`
		Description json.RawMessage `json:"description"`
		Project     struct {
			Key string `json:"key"`
		} `json:"project"`
	} `json:"fields"`
}

var jiraIssueFields = []string{"summary", "status", "assignee", "reporter", "labels", "created", "updated", "project"}

// jiraTime turns Jira's 2024-01-02T03:04:05.000+0000 into RFC 3339, which every view parses.
func jiraTime(value string) string {
	for _, layout := range []string{"2006-01-02T15:04:05.000-0700", "2006-01-02T15:04:05-0700", time.RFC3339Nano} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Format(time.RFC3339)
		}
	}
	return value
}

func jiraDate(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02") }

// sourceJQL is the source's query for issues in state "open", "closed" or "all".
func sourceJQL(source JiraSource, state string) string {
	jql := fmt.Sprintf("project = %q", source.ProjectKey)
	if filter := strings.TrimSpace(source.JQL); filter != "" {
		jql += " AND (" + filter + ")"
	}
	switch state {
	case "open":
		jql += " AND statusCategory != Done"
	case "closed":
		jql += " AND statusCategory = Done"
	}
	return jql + " ORDER BY updated DESC"
}

// Items reads the source's most recently updated issues, up to maxJiraIssues.
func (c JiraClient) Items(ctx context.Context, source JiraSource, state string, limit int) ([]jiraIssue, error) {
	if state != "open" && state != "closed" && state != "all" {
		return nil, errors.New("Invalid Jira state.")
	}
	if limit <= 0 || limit > maxJiraIssues {
		limit = maxJiraIssues
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	issues := []jiraIssue{}
	token := ""
	for {
		body := map[string]any{"jql": sourceJQL(source, state), "fields": jiraIssueFields, "maxResults": min(100, limit-len(issues))}
		if token != "" {
			body["nextPageToken"] = token
		}
		var page struct {
			Issues        []jiraIssue `json:"issues"`
			NextPageToken string      `json:"nextPageToken"`
			IsLast        bool        `json:"isLast"`
		}
		if err := c.request(ctx, http.MethodPost, "/rest/api/3/search/jql", body, &page); err != nil {
			return nil, err
		}
		issues = append(issues, page.Issues...)
		if page.IsLast || page.NextPageToken == "" || page.NextPageToken == token || len(page.Issues) == 0 || len(issues) >= limit {
			return issues, nil
		}
		token = page.NextPageToken
	}
}

type jiraComment struct {
	ID      string          `json:"id"`
	Author  *jiraUser       `json:"author"`
	Body    json.RawMessage `json:"body"`
	Created string          `json:"created"`
}

// Detail reads an issue of the source with its description and comments, oldest first.
func (c JiraClient) Detail(ctx context.Context, source JiraSource, id string) (jiraIssue, []jiraComment, error) {
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return jiraIssue{}, nil, errors.New("Invalid Jira issue.")
	}
	var issue jiraIssue
	fields := strings.Join(append(jiraIssueFields, "description"), ",")
	if err := c.request(ctx, http.MethodGet, "/rest/api/3/issue/"+id+"?fields="+url.QueryEscape(fields), nil, &issue); err != nil {
		return jiraIssue{}, nil, err
	}
	if issue.ID != id || issue.Fields.Project.Key != source.ProjectKey {
		return jiraIssue{}, nil, errors.New("Jira issue is unavailable in this source.")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	comments := []jiraComment{}
	for start := 0; ; {
		var page struct {
			Comments []jiraComment `json:"comments"`
			Total    int           `json:"total"`
		}
		if err := c.request(ctx, http.MethodGet, "/rest/api/3/issue/"+id+"/comment?orderBy=created&maxResults=100&startAt="+strconv.Itoa(start), nil, &page); err != nil {
			return jiraIssue{}, nil, err
		}
		comments = append(comments, page.Comments...)
		start += len(page.Comments)
		if len(page.Comments) == 0 || start >= page.Total || len(comments) >= 2000 {
			return issue, comments, nil
		}
	}
}

func (s *Store) JiraSource(workspaceID, sourceID string) (JiraSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return JiraSource{}, err
	}
	for _, source := range p.JiraSources {
		if source.ID == sourceID {
			return source, nil
		}
	}
	return JiraSource{}, errors.New("Jira source not found.")
}

// ValidateJiraSource checks the fields a source is saved with, before the app asks Jira.
func ValidateJiraSource(source JiraSource) (JiraSource, error) {
	source.ProjectKey = strings.TrimSpace(source.ProjectKey)
	source.JQL = strings.TrimSpace(source.JQL)
	switch {
	case !jiraProjectPattern.MatchString(source.ProjectKey):
		return source, errors.New("Choose a Jira project.")
	case len(source.JQL) > maxJiraJQLSize:
		return source, errors.New("The JQL filter is too long.")
	case jiraOrderBy.MatchString(source.JQL):
		return source, errors.New("Leave ORDER BY out of the JQL filter. Work Items sorts the issues itself.")
	}
	return source, nil
}

func (s *Store) SaveJiraSource(workspaceID string, source JiraSource) (State, error) {
	source, err := ValidateJiraSource(source)
	if err != nil {
		return State{}, err
	}
	source.Name = strings.TrimSpace(source.Name)
	if source.Name == "" || !jiraSitePattern.MatchString(source.Site) {
		return State{}, errors.New("Choose a Jira project.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	if source.RepositoryID != "" && !slices.ContainsFunc(p.Repositories, func(r *Repository) bool { return r.ID == source.RepositoryID }) {
		return State{}, errors.New("Choose a repository in this workspace.")
	}
	for i, old := range p.JiraSources {
		if old.ID == source.ID {
			p.JiraSources[i] = source
			s.changedLocked()
			return s.snapshotLocked(), nil
		}
	}
	if source.ID != "" {
		return State{}, errors.New("Jira source not found.")
	}
	source.ID = "jira:" + uuid.NewString()
	p.JiraSources = append(p.JiraSources, source)
	s.changedLocked()
	return s.snapshotLocked(), nil
}

func (s *Store) RemoveJiraSource(workspaceID, sourceID string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.workspaceLocked(workspaceID)
	if err != nil {
		return State{}, err
	}
	for i, source := range p.JiraSources {
		if source.ID == sourceID {
			p.JiraSources = append(p.JiraSources[:i], p.JiraSources[i+1:]...)
			p.HiddenSources = slices.DeleteFunc(p.HiddenSources, func(id string) bool { return id == sourceID })
			s.changedLocked()
			return s.snapshotLocked(), nil
		}
	}
	return State{}, errors.New("Jira source not found.")
}

// jiraProvider reads the issues of a Jira Cloud project.
type jiraProvider struct{}

// jiraLabelColor is neutral: Jira labels have no color.
const jiraLabelColor = "8b8d98"

func jiraWorkItem(issue jiraIssue, source Source, site string) WorkItem {
	state := "open"
	if issue.Fields.Status.Category.Key == "done" {
		state = "closed"
	}
	item := WorkItem{
		Provider: "jira", SourceID: source.ID, RepositoryID: source.RepositoryID,
		ID: issue.ID, Identifier: issue.Key, Title: issue.Fields.Summary, URL: "https://" + site + "/browse/" + issue.Key,
		State: state, Status: issue.Fields.Status.Name, Assignees: []Person{}, Labels: []Label{},
		CreatedAt: jiraTime(issue.Fields.Created), UpdatedAt: jiraTime(issue.Fields.Updated),
		Author: issue.Fields.Reporter.person(),
		Can:    ItemCapabilities{Comments: true, ChooseRepository: true},
	}
	if assignee := issue.Fields.Assignee.person(); assignee != nil {
		item.Assignees = append(item.Assignees, *assignee)
	}
	for _, label := range issue.Fields.Labels {
		item.Labels = append(item.Labels, Label{Name: label, Color: jiraLabelColor})
	}
	return item
}

// jiraSource returns the workspace's client and the source's configuration. A source saved
// for another site waits for the workspace to connect to that site again.
func (s *Store) jiraSource(workspaceID string, source Source) (JiraClient, JiraSource, error) {
	if s.JiraClient == nil {
		return JiraClient{}, JiraSource{}, errors.New("Jira is unavailable.")
	}
	client, err := s.JiraClient(workspaceID)
	if err != nil {
		return JiraClient{}, JiraSource{}, err
	}
	config, err := s.JiraSource(workspaceID, source.ID)
	if err != nil {
		return JiraClient{}, JiraSource{}, err
	}
	if client.Token != "" && client.Site != config.Site {
		return JiraClient{}, JiraSource{}, fmt.Errorf("This source reads %s. Connect Jira to that site in Edit Workspace → Work Items.", config.Site)
	}
	return client, config, nil
}

func (jiraProvider) items(s *Store, workspaceID string, source Source, state string) ([]WorkItem, error) {
	client, config, err := s.jiraSource(workspaceID, source)
	if err != nil {
		return nil, err
	}
	issues, err := client.Items(context.Background(), config, state, maxJiraIssues)
	if err != nil {
		return nil, err
	}
	items := make([]WorkItem, 0, len(issues))
	for _, issue := range issues {
		items = append(items, jiraWorkItem(issue, source, config.Site))
	}
	return items, nil
}

func (jiraProvider) detail(s *Store, workspaceID string, source Source, id string) (WorkItemDetail, error) {
	client, config, err := s.jiraSource(workspaceID, source)
	if err != nil {
		return WorkItemDetail{}, err
	}
	issue, comments, err := client.Detail(context.Background(), config, id)
	if err != nil {
		return WorkItemDetail{}, err
	}
	item := jiraWorkItem(issue, source, config.Site)
	body := adfMarkdown(issue.Fields.Description)
	detail := WorkItemDetail{
		WorkItem: item,
		Body:     body,
		Comments: []Comment{},
		Prompt:   fmt.Sprintf("Work on this Jira issue: %s\n%s: %s\n\nIssue description (Markdown):\n%s", item.URL, issue.Key, issue.Fields.Summary, body),
	}
	// Agents cannot read Jira themselves, so the prompt carries the discussion too.
	if len(comments) > 0 {
		detail.Prompt += "\n\nIssue comments (Markdown), oldest first:"
	}
	for _, comment := range comments {
		author := comment.Author.person()
		name := "Deleted user"
		if author != nil {
			name = author.Login
		}
		text, created := adfMarkdown(comment.Body), jiraTime(comment.Created)
		detail.Comments = append(detail.Comments, Comment{ID: comment.ID, Author: author, CreatedAt: created, Body: text})
		detail.Prompt += fmt.Sprintf("\n\n%s (%s):\n%s", name, created, text)
	}
	return detail, nil
}
