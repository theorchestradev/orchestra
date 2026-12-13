package core

import (
	"encoding/json"
	"errors"
)

// The keychain holds a workspace's Jira site, email and API token together as JSON.

func JiraCredentials(service string) (JiraConnection, error) {
	raw, err := jiraCredential(service)
	if err != nil || raw == "" {
		return JiraConnection{}, err
	}
	var connection JiraConnection
	if json.Unmarshal([]byte(raw), &connection) != nil {
		return JiraConnection{}, errors.New("The saved Jira connection is unreadable. Disconnect and connect again.")
	}
	return connection, nil
}
func SaveJiraCredentials(service string, connection JiraConnection) error {
	data, err := json.Marshal(connection)
	if err != nil {
		return err
	}
	return saveJiraCredential(service, string(data))
}
func RemoveJiraCredentials(service string) error { return removeJiraCredential(service) }
