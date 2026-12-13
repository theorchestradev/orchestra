package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"

	"github.com/theorchestradev/orchestra/internal/core"
)

func jiraKeyService(workspace string) string {
	service := "com.orchestra.jira"
	if path := os.Getenv("ORCHESTRA_STATE_FILE"); path != "" {
		service += fmt.Sprintf(".workspace-%x", sha256.Sum256([]byte(path)))
	}
	return service + fmt.Sprintf(".%x", sha256.Sum256([]byte(workspace)))
}
func (a *App) jiraClient(workspace string) (core.JiraClient, error) {
	if err := a.ready(); err != nil {
		return core.JiraClient{}, err
	}
	if err := a.linearWorkspace(workspace); err != nil {
		return core.JiraClient{}, err
	}
	connection, err := core.JiraCredentials(jiraKeyService(workspace))
	return core.JiraClient{JiraConnection: connection}, err
}

// JiraAccount is the workspace's Jira Cloud account, or empty when it is not connected.
func (a *App) JiraAccount(workspace string) (core.JiraAccount, error) {
	client, err := a.jiraClient(workspace)
	if err != nil || client.Token == "" {
		return core.JiraAccount{}, err
	}
	return client.Account(a.ctx)
}
func (a *App) ConnectJira(workspace, site, email, token string) (core.JiraAccount, error) {
	if err := a.ready(); err != nil {
		return core.JiraAccount{}, err
	}
	if err := a.linearWorkspace(workspace); err != nil {
		return core.JiraAccount{}, err
	}
	site, err := core.NormalizeJiraSite(site)
	if err != nil {
		return core.JiraAccount{}, err
	}
	email, token = strings.TrimSpace(email), strings.TrimSpace(token)
	if !strings.Contains(email, "@") || token == "" {
		return core.JiraAccount{}, fmt.Errorf("Enter the email of your Atlassian account and an API token.")
	}
	connection := core.JiraConnection{Site: site, Email: email, Token: token}
	account, err := (core.JiraClient{JiraConnection: connection}).Account(a.ctx)
	if err != nil {
		return core.JiraAccount{}, err
	}
	if err = core.SaveJiraCredentials(jiraKeyService(workspace), connection); err != nil {
		return core.JiraAccount{}, err
	}
	return account, nil
}
func (a *App) DisconnectJira(workspace string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := a.linearWorkspace(workspace); err != nil {
		return err
	}
	return core.RemoveJiraCredentials(jiraKeyService(workspace))
}
func (a *App) JiraProjects(workspace string) ([]core.JiraProject, error) {
	client, err := a.jiraClient(workspace)
	if err != nil {
		return nil, err
	}
	return client.Projects(a.ctx)
}

// SaveJiraSource names the source from Jira and runs its query once, so a project the account
// cannot browse or a JQL filter Jira rejects fails here instead of in Work Items.
func (a *App) SaveJiraSource(workspace string, source core.JiraSource) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	source, err := core.ValidateJiraSource(source)
	if err != nil {
		return core.State{}, err
	}
	client, err := a.jiraClient(workspace)
	if err != nil {
		return core.State{}, err
	}
	projects, err := client.Projects(a.ctx)
	if err != nil {
		return core.State{}, err
	}
	source.Name = ""
	for _, project := range projects {
		if project.ID == source.ProjectKey {
			source.Name = project.Name + " (" + project.ID + ")"
		}
	}
	if source.Name == "" {
		return core.State{}, fmt.Errorf("Choose a Jira project your account can browse.")
	}
	if _, err := client.Items(a.ctx, source, "all", 1); err != nil {
		return core.State{}, err
	}
	source.Site = client.Site
	return a.store.SaveJiraSource(workspace, source)
}
func (a *App) RemoveJiraSource(workspace, source string) (core.State, error) {
	if err := a.ready(); err != nil {
		return core.State{}, err
	}
	return a.store.RemoveJiraSource(workspace, source)
}
