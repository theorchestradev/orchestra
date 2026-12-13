//go:build (!darwin || !cgo) && !windows

package core

func jiraSecret(service, operation, value string) (string, error) {
	return desktopSecret(service, "jira-connection", "Orchestra Jira Cloud connection", "Jira", operation, value)
}
func jiraCredential(service string) (string, error) { return jiraSecret(service, "lookup", "") }
func saveJiraCredential(service, value string) error {
	_, err := jiraSecret(service, "store", value)
	return err
}
func removeJiraCredential(service string) error {
	_, err := jiraSecret(service, "clear", "")
	return err
}
