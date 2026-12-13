# Jira Cloud Work Items

Open **Settings**, select your workspace under **Workspaces**, and find **Jira Cloud** in
its Work Items settings. The workspace menu’s **Edit Workspace…** opens the same page.

Connect with three values:

- **Site:** your Jira Cloud address, such as `example.atlassian.net`. A bare name such as
  `example` means `example.atlassian.net`. Jira Data Center and Server are not supported.
- **Email:** the email of your Atlassian account.
- **API token:** create one at
  <https://id.atlassian.com/manage-profile/security/api-tokens>. Jira authenticates the
  email and token together.

Orchestra checks the connection with Jira, then stores the site, email and token together
in macOS Keychain, the Linux desktop Secret Service (`secret-tool`, provided by
`libsecret-tools` on Ubuntu) or Windows Credential Manager. There is no plaintext fallback.
The token is never saved in workspace state, sent anywhere but your Jira site, or included
in session prompts. Organizations that block API tokens need OAuth, which Orchestra does
not offer yet.

Each workspace has its own Jira connection. **Disconnect** removes it from the keychain but
keeps the workspace's sources and session links. A source remembers the site it reads; when
the workspace connects to another site, that source reports the site it needs instead of
reading the wrong one.

## Sources

Click **Add Jira Source**, choose a project and, optionally, a **JQL filter** such as
`assignee = currentUser()` or `labels = desktop`. Orchestra runs the query once before
saving, so a filter Jira rejects shows Jira's message. Leave `ORDER BY` out: Work Items
orders issues by their last update. An optional default execution repository preselects
where **Work on** runs.

**Work Items** lists up to the 1,000 most recently updated issues of each Jira source,
beside GitHub and Linear. Open/Closed follows Jira's status categories: issues in the
**Done** category are closed and the others are open. Rows and details show the native
status name, the assignee and the labels.

Open an issue to read its description and comments. Jira stores them in the Atlassian
Document Format, which Orchestra converts to Markdown: headings, lists, tables, code,
quotes, links and mentions keep their shape, and attachments become a note to open the
issue in Jira, since Orchestra does not forward the token to images or links.

**Work on** asks for an execution repository and starts an ordinary session with the issue
link, key, title, description and comments, oldest first. Branch names fill `{identifier}`
with the issue key, such as `eng-123`.

Jira is read-only in Orchestra: statuses, assignees, labels and comments cannot be changed
here. Use the issue's link to open it in Jira.

API reference: <https://developer.atlassian.com/cloud/jira/platform/rest/v3/>.
