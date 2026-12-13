package core

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Jira Cloud returns descriptions and comments in the Atlassian Document Format, a JSON tree.
// adfMarkdown renders it as Markdown for the views and for agent prompts. Unknown nodes keep
// their text, and attachments become a note, since Orchestra does not forward the Jira token.

type adfNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Marks   []adfMark      `json:"marks"`
	Content []adfNode      `json:"content"`
}

type adfMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs"`
}

const maxADFDepth = 64

func adfMarkdown(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	// Some fields hold plain text instead of a document.
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var doc adfNode
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(adfBlocks(doc.Content, 0))
}

func adfAttr(n adfNode, key string) string {
	switch v := n.Attrs[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ""
}

// adfBlocks renders block nodes separated by blank lines.
func adfBlocks(nodes []adfNode, depth int) string {
	if depth > maxADFDepth {
		return ""
	}
	blocks := []string{}
	for _, n := range nodes {
		var block strings.Builder
		adfBlock(&block, n, depth)
		if text := strings.TrimRight(block.String(), "\n "); strings.TrimSpace(text) != "" {
			blocks = append(blocks, text)
		}
	}
	return strings.Join(blocks, "\n\n")
}

func adfBlock(b *strings.Builder, n adfNode, depth int) {
	switch n.Type {
	case "paragraph":
		b.WriteString(adfInline(n.Content))
	case "heading":
		level, _ := strconv.Atoi(adfAttr(n, "level"))
		level = min(max(level, 1), 6)
		b.WriteString(strings.Repeat("#", level) + " " + adfInline(n.Content))
	case "bulletList", "orderedList":
		number, _ := strconv.Atoi(adfAttr(n, "order"))
		number = max(number, 1)
		for _, item := range n.Content {
			marker := "- "
			if n.Type == "orderedList" {
				marker = strconv.Itoa(number) + ". "
				number++
			}
			lines := strings.Split(adfBlocks(item.Content, depth+1), "\n")
			indent := strings.Repeat(" ", len(marker))
			for i, line := range lines {
				if i == 0 {
					b.WriteString(marker + line + "\n")
				} else if line == "" {
					b.WriteString("\n")
				} else {
					b.WriteString(indent + line + "\n")
				}
			}
		}
	case "taskList":
		for _, item := range n.Content {
			check := "[ ]"
			if adfAttr(item, "state") == "DONE" {
				check = "[x]"
			}
			b.WriteString("- " + check + " " + adfInline(item.Content) + "\n")
		}
	case "codeBlock":
		fence := "```"
		code := adfPlain(n.Content)
		for strings.Contains(code, fence) {
			fence += "`"
		}
		b.WriteString(fence + adfAttr(n, "language") + "\n" + code + "\n" + fence)
	case "blockquote", "panel":
		for _, line := range strings.Split(adfBlocks(n.Content, depth+1), "\n") {
			b.WriteString(strings.TrimRight("> "+line, " ") + "\n")
		}
	case "rule":
		b.WriteString("---")
	case "table":
		adfTable(b, n)
	case "mediaSingle", "mediaGroup", "media", "mediaInline":
		b.WriteString("_[Attachment: open the issue in Jira to view it]_")
	case "expand", "nestedExpand":
		if title := adfAttr(n, "title"); title != "" {
			b.WriteString("**" + title + "**\n\n")
		}
		b.WriteString(adfBlocks(n.Content, depth+1))
	default:
		if len(n.Content) > 0 && adfIsBlock(n.Content[0]) {
			b.WriteString(adfBlocks(n.Content, depth+1))
		} else {
			b.WriteString(adfInline([]adfNode{n}))
		}
	}
}

func adfIsBlock(n adfNode) bool {
	switch n.Type {
	case "paragraph", "heading", "bulletList", "orderedList", "codeBlock", "blockquote", "panel",
		"rule", "table", "mediaSingle", "mediaGroup", "expand", "nestedExpand", "taskList":
		return true
	}
	return false
}

func adfTable(b *strings.Builder, n adfNode) {
	for r, row := range n.Content {
		cells := []string{}
		for _, cell := range row.Content {
			text := strings.Join(strings.Fields(strings.ReplaceAll(adfBlocks(cell.Content, 1), "|", `\|`)), " ")
			cells = append(cells, text)
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
		if r == 0 {
			b.WriteString(strings.Repeat("| --- ", len(cells)) + "|\n")
		}
	}
}

// adfPlain is the text of inline nodes without formatting, for code blocks.
func adfPlain(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == "hardBreak" {
			b.WriteString("\n")
		}
		b.WriteString(n.Text)
	}
	return b.String()
}

func adfInline(nodes []adfNode) string {
	var b strings.Builder
	for _, n := range nodes {
		switch n.Type {
		case "text":
			b.WriteString(adfMarked(n.Text, n.Marks))
		case "hardBreak":
			b.WriteString("  \n")
		case "mention":
			b.WriteString("@" + strings.TrimPrefix(adfAttr(n, "text"), "@"))
		case "emoji":
			if text := adfAttr(n, "text"); text != "" {
				b.WriteString(text)
			} else {
				b.WriteString(adfAttr(n, "shortName"))
			}
		case "inlineCard", "blockCard", "embedCard":
			if url := adfAttr(n, "url"); url != "" {
				b.WriteString("<" + url + ">")
			}
		case "status":
			b.WriteString("`" + adfAttr(n, "text") + "`")
		case "date":
			if ms, err := strconv.ParseInt(adfAttr(n, "timestamp"), 10, 64); err == nil {
				b.WriteString(jiraDate(ms))
			}
		case "mediaInline", "media":
			b.WriteString("_[Attachment]_")
		default:
			b.WriteString(n.Text + adfInline(n.Content))
		}
	}
	return b.String()
}

func adfMarked(text string, marks []adfMark) string {
	if text == "" {
		return ""
	}
	link := ""
	for _, m := range marks {
		if m.Type == "code" {
			fence := "`"
			for strings.Contains(text, fence) {
				fence += "`"
			}
			text = fence + text + fence
		}
	}
	for _, m := range marks {
		switch m.Type {
		case "strong":
			text = "**" + text + "**"
		case "em":
			text = "_" + text + "_"
		case "strike":
			text = "~~" + text + "~~"
		case "link":
			if href, _ := m.Attrs["href"].(string); href != "" {
				link = href
			}
		}
	}
	if link != "" {
		text = "[" + text + "](" + strings.ReplaceAll(link, ")", "%29") + ")"
	}
	return text
}
