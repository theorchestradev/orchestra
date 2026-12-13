//go:build !windows

package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNormalizeJiraSite(t *testing.T) {
	for input, want := range map[string]string{
		"acme.atlassian.net":                          "acme.atlassian.net",
		" https://Acme.atlassian.net/jira/software/ ": "acme.atlassian.net",
		"acme":                          "acme.atlassian.net",
		"http://acme.atlassian.net?x=1": "acme.atlassian.net",
	} {
		if got, err := NormalizeJiraSite(input); err != nil || got != want {
			t.Errorf("%q = %q, %v", input, got, err)
		}
	}
	for _, bad := range []string{"", "jira.example.com", "acme.atlassian.net.evil.com", "user@acme.atlassian.net", "-acme.atlassian.net"} {
		if got, err := NormalizeJiraSite(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestADFMarkdown(t *testing.T) {
	doc := `{"type":"doc","version":1,"content":[
		{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Steps"}]},
		{"type":"paragraph","content":[{"type":"text","text":"Open "},{"type":"text","text":"Settings","marks":[{"type":"strong"}]},{"type":"text","text":" and see "},{"type":"text","text":"docs","marks":[{"type":"link","attrs":{"href":"https://example.com/a)b"}}]},{"type":"hardBreak"},{"type":"mention","attrs":{"text":"@Ana"}},{"type":"text","text":" "},{"type":"text","text":"x()","marks":[{"type":"code"}]}]},
		{"type":"bulletList","content":[
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]},{"type":"orderedList","attrs":{"order":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested"}]}]}]}]},
			{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]}]}]},
		{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"fmt.Println(\"` + "```" + `\")"}]},
		{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"quoted"}]}]},
		{"type":"table","content":[
			{"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"A|B"}]}]},{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"C"}]}]}]},
			{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"2"}]}]}]}]},
		{"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"x"}}]},
		{"type":"rule"},
		{"type":"futureBlock","content":[{"type":"paragraph","content":[{"type":"text","text":"kept"}]}]}
	]}`
	want := strings.Join([]string{
		"## Steps",
		"Open **Settings** and see [docs](https://example.com/a%29b)  \n@Ana `x()`",
		"- one\n\n  3. nested\n- two",
		"````go\nfmt.Println(\"```\")\n````",
		"> quoted",
		"| A\\|B | C |\n| --- | --- |\n| 1 | 2 |",
		"_[Attachment: open the issue in Jira to view it]_",
		"---",
		"kept",
	}, "\n\n")
	if got := adfMarkdown(json.RawMessage(doc)); got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
	if got := adfMarkdown(json.RawMessage(`"plain"`)); got != "plain" {
		t.Fatal(got)
	}
	if got := adfMarkdown(json.RawMessage(`null`)); got != "" {
		t.Fatal(got)
	}
}

// jiraServer answers the Jira Cloud calls Orchestra makes and checks their credentials.
func jiraServer(t *testing.T, searches *[]map[string]any) *httptest.Server {
	t.Helper()
	issue := func(id, key, status, category string) map[string]any {
		return map[string]any{"id": id, "key": key, "fields": map[string]any{
			"summary": "Issue " + key, "status": map[string]any{"name": status, "statusCategory": map[string]string{"key": category}},
			"assignee": map[string]any{"accountId": "a1", "displayName": "Ana", "avatarUrls": map[string]string{"48x48": "https://avatar/ana"}},
			"reporter": nil, "labels": []string{"backend"}, "created": "2026-01-02T03:04:05.000+0000", "updated": "2026-01-03T03:04:05.000-0300",
			"project":     map[string]string{"key": "ENG"},
			"description": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": "Body"}}}}},
		}}
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, token, ok := r.BasicAuth(); !ok || user != "me@acme.dev" || token != "test-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"errorMessages":["test-secret is wrong"]}`)
			return
		}
		switch {
		case r.URL.Path == "/rest/api/3/myself":
			fmt.Fprint(w, `{"accountId":"me","displayName":"Me"}`)
		case r.URL.Path == "/rest/api/3/project/search":
			if r.URL.Query().Get("startAt") == "0" {
				fmt.Fprint(w, `{"values":[{"key":"ENG","name":"Engineering"}],"isLast":false}`)
			} else {
				fmt.Fprint(w, `{"values":[{"key":"OPS","name":"Operations"}],"isLast":true}`)
			}
		case r.URL.Path == "/rest/api/3/search/jql":
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			*searches = append(*searches, body)
			if strings.Contains(body["jql"].(string), "bogus") {
				w.WriteHeader(http.StatusBadRequest)
				fmt.Fprint(w, `{"errorMessages":["Field 'bogus' does not exist."]}`)
				return
			}
			if body["nextPageToken"] == nil {
				json.NewEncoder(w).Encode(map[string]any{"issues": []any{issue("10001", "ENG-1", "In Progress", "indeterminate")}, "nextPageToken": "p2"})
			} else {
				json.NewEncoder(w).Encode(map[string]any{"issues": []any{issue("10002", "ENG-2", "Done", "done")}, "isLast": true})
			}
		case r.URL.Path == "/rest/api/3/issue/10001":
			json.NewEncoder(w).Encode(issue("10001", "ENG-1", "In Progress", "indeterminate"))
		case r.URL.Path == "/rest/api/3/issue/20000":
			other := issue("20000", "OPS-1", "To Do", "new")
			other["fields"].(map[string]any)["project"] = map[string]string{"key": "OPS"}
			json.NewEncoder(w).Encode(other)
		case r.URL.Path == "/rest/api/3/issue/10001/comment":
			if r.URL.Query().Get("startAt") == "0" {
				fmt.Fprint(w, `{"total":2,"comments":[{"id":"c1","author":{"accountId":"a1","displayName":"Ana"},"created":"2026-01-04T00:00:00.000+0000","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First"}]}]}}]}`)
			} else {
				fmt.Fprint(w, `{"total":2,"comments":[{"id":"c2","created":"2026-01-05T00:00:00.000+0000","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Later","marks":[{"type":"strong"}]}]}]}}]}`)
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestJiraClient(t *testing.T) {
	var searches []map[string]any
	server := jiraServer(t, &searches)
	defer server.Close()
	client := JiraClient{JiraConnection: JiraConnection{Site: "acme.atlassian.net", Email: "me@acme.dev", Token: "test-secret"}, HTTP: server.Client(), Endpoint: server.URL}
	account, err := client.Account(context.Background())
	if err != nil || account.ID != "me" || account.Site != "acme.atlassian.net" {
		t.Fatalf("%+v %v", account, err)
	}
	projects, err := client.Projects(context.Background())
	if got := fmt.Sprint(projects); err != nil || got != "[{ENG Engineering} {OPS Operations}]" {
		t.Fatal(got, err)
	}
	source := JiraSource{ProjectKey: "ENG", JQL: "assignee = currentUser()"}
	issues, err := client.Items(context.Background(), source, "open", 0)
	if err != nil || len(issues) != 2 || len(searches) != 2 {
		t.Fatalf("%d issues, %d searches, %v", len(issues), len(searches), err)
	}
	if got := searches[0]["jql"]; got != `project = "ENG" AND (assignee = currentUser()) AND statusCategory != Done ORDER BY updated DESC` {
		t.Fatal(got)
	}
	if searches[1]["nextPageToken"] != "p2" {
		t.Fatal(searches[1])
	}
	if _, err := client.Items(context.Background(), JiraSource{ProjectKey: "ENG", JQL: "bogus = 1"}, "all", 0); err == nil || !strings.Contains(err.Error(), "Field 'bogus' does not exist.") {
		t.Fatal(err)
	}
	bad := client
	bad.Token = "wrong"
	if _, err := bad.Account(context.Background()); err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "authentication") {
		t.Fatal(err)
	}
	if _, _, err := client.Detail(context.Background(), source, "20000"); err == nil {
		t.Fatal("an issue of another project was read")
	}
	if _, _, err := client.Detail(context.Background(), source, "../myself"); err == nil {
		t.Fatal("a path was accepted as an issue id")
	}
}

func TestJiraSourcesAndWorkItems(t *testing.T) {
	var searches []map[string]any
	server := jiraServer(t, &searches)
	defer server.Close()
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	for _, bad := range []JiraSource{
		{Name: "Eng", Site: "acme.atlassian.net", ProjectKey: "eng"},
		{Name: "Eng", Site: "evil.com", ProjectKey: "ENG"},
		{Name: "Eng", Site: "acme.atlassian.net", ProjectKey: "ENG", JQL: "status = Done order  BY created"},
		{Name: "Eng", Site: "acme.atlassian.net", ProjectKey: "ENG", RepositoryID: "outside"},
	} {
		if _, err := s.SaveJiraSource(p.ID, bad); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
	state, err := s.SaveJiraSource(p.ID, JiraSource{Name: "Engineering (ENG)", Site: "acme.atlassian.net", ProjectKey: "ENG", RepositoryID: p.Repositories[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	source := state.Workspaces[0].JiraSources[0]
	if !strings.HasPrefix(source.ID, "jira:") {
		t.Fatal(source.ID)
	}
	listed := state.Workspaces[0].Sources
	if last := listed[len(listed)-1]; last.ID != source.ID || last.Provider != "jira" || last.URL != "https://acme.atlassian.net" {
		t.Fatalf("%+v", last)
	}
	connection := JiraConnection{Site: "acme.atlassian.net", Email: "me@acme.dev", Token: "test-secret"}
	s.JiraClient = func(string) (JiraClient, error) {
		return JiraClient{JiraConnection: connection, HTTP: server.Client(), Endpoint: server.URL}, nil
	}
	items, err := s.WorkItems(p.ID, source.ID, "all")
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	first := items[0]
	if first.Provider != "jira" || first.Identifier != "ENG-1" || first.URL != "https://acme.atlassian.net/browse/ENG-1" || first.State != "open" ||
		first.Status != "In Progress" || first.UpdatedAt != "2026-01-03T06:04:05Z" || first.Author != nil || first.Assignees[0].Login != "Ana" ||
		first.Labels[0].Name != "backend" || !first.Can.ChooseRepository || first.Can.EditState || items[1].State != "closed" {
		t.Fatalf("%+v", first)
	}
	detail, err := s.WorkItemDetail(p.ID, source.ID, "10001")
	if err != nil || detail.Body != "Body" || len(detail.Comments) != 2 || detail.Comments[1].Author != nil || detail.Comments[1].Body != "**Later**" {
		t.Fatalf("%+v %v", detail, err)
	}
	if want := "Work on this Jira issue: https://acme.atlassian.net/browse/ENG-1\nENG-1: Issue ENG-1\n\nIssue description (Markdown):\nBody\n\nIssue comments (Markdown), oldest first:\n\nAna (2026-01-04T00:00:00Z):\nFirst\n\nDeleted user (2026-01-05T00:00:00Z):\n**Later**"; detail.Prompt != want {
		t.Fatal(detail.Prompt)
	}
	if _, err := s.WorkItemOptions(p.ID, source.ID, "state"); err == nil {
		t.Fatal("Jira items must be read-only")
	}
	// A session from a Jira issue chooses its repository and keeps the link.
	ref := &WorkItemReference{Provider: "jira", ID: "10001", Identifier: "ENG-1", URL: first.URL}
	if _, err = s.CreateSession(p.ID, "", "codex", "Jira", "", true, ref, "", "", "", "", ""); err == nil {
		t.Fatal("implicit execution repository accepted")
	}
	if _, err = s.CreateSession(p.ID, p.Repositories[0].ID, "codex", "Jira", "", false, ref, "", "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{"https://acme.atlassian.net.evil.com/browse/ENG-1", "http://acme.atlassian.net/browse/ENG-1", "https://github.com/x"} {
		if validateWorkItemReference(WorkItemReference{Provider: "jira", ID: "1", URL: url}) == nil {
			t.Fatal("accepted", url)
		}
	}
	// A connection to another site leaves the source waiting instead of reading the wrong site.
	connection.Site = "other.atlassian.net"
	if _, err := s.WorkItems(p.ID, source.ID, "open"); err == nil || !strings.Contains(err.Error(), "acme.atlassian.net") {
		t.Fatal(err)
	}
	if state, err = s.RemoveJiraSource(p.ID, source.ID); err != nil || len(state.Workspaces[0].JiraSources) != 0 {
		t.Fatal(err)
	}
}

func TestJiraClientNeverFollowsRedirects(t *testing.T) {
	hits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer server.Close()
	client := JiraClient{JiraConnection: JiraConnection{Site: "acme.atlassian.net", Email: "me@acme.dev", Token: "test-secret"}, HTTP: server.Client(), Endpoint: server.URL}
	if _, err := client.Account(context.Background()); err == nil || hits != 0 {
		t.Fatal(err, hits)
	}
}
