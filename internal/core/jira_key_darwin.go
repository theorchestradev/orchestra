//go:build darwin && cgo

package core

func jiraCredential(service string) (string, error) { return platformCredential(service, 0, "") }
func saveJiraCredential(service, value string) error {
	_, err := platformCredential(service, 1, value)
	return err
}
func removeJiraCredential(service string) error {
	_, err := platformCredential(service, 2, "")
	return err
}
