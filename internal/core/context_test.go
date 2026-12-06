//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseContextObservation(t *testing.T) {
	valid := func(c *SessionContext, err error) bool { return err == nil && c != nil }
	for _, tc := range []struct {
		name, data string
		ok         bool
		tokens     *int64
	}{
		{"known", `{"version":1,"conversationID":"c","model":"p/m","tokens":1200,"contextWindow":200000,"observedAt":1}`, true, tokenCount(1200)},
		{"genuine zero", `{"version":1,"conversationID":"c","model":"","tokens":0,"contextWindow":200000,"observedAt":1}`, true, tokenCount(0)},
		{"unknown after compaction", `{"version":1,"conversationID":"c","model":"","tokens":null,"contextWindow":200000,"observedAt":1}`, true, nil},
		{"no model", `{"version":1,"conversationID":"c","model":"","tokens":null,"contextWindow":null,"observedAt":1}`, true, nil},
		{"over the window", `{"version":1,"conversationID":"c","model":"","tokens":250000,"contextWindow":200000,"observedAt":1}`, true, tokenCount(250000)},
		{"other conversation", `{"version":1,"conversationID":"old","model":"","tokens":1,"contextWindow":2,"observedAt":1}`, false, nil},
		{"future version", `{"version":2,"conversationID":"c","model":"","tokens":1,"contextWindow":2,"observedAt":1}`, false, nil},
		{"negative tokens", `{"version":1,"conversationID":"c","model":"","tokens":-1,"contextWindow":2,"observedAt":1}`, false, nil},
		{"zero window", `{"version":1,"conversationID":"c","model":"","tokens":1,"contextWindow":0,"observedAt":1}`, false, nil},
		{"tokens without window", `{"version":1,"conversationID":"c","model":"","tokens":1,"contextWindow":null,"observedAt":1}`, false, nil},
		{"no time", `{"version":1,"conversationID":"c","model":"","tokens":1,"contextWindow":2}`, false, nil},
		{"fractional", `{"version":1,"conversationID":"c","model":"","tokens":1.5,"contextWindow":2,"observedAt":1}`, false, nil},
		{"extra content", `{"version":1,"conversationID":"c","model":"","tokens":1,"contextWindow":2,"observedAt":1,"prompt":"secret"}`, false, nil},
		{"truncated", `{"version":1,"conversationID":"c"`, false, nil},
	} {
		c, err := parseContextObservation([]byte(tc.data), "c")
		if valid(c, err) != tc.ok {
			t.Fatalf("%s: got %+v, %v", tc.name, c, err)
		}
		if tc.ok && (c.Tokens == nil) != (tc.tokens == nil) || tc.ok && c.Tokens != nil && *c.Tokens != *tc.tokens {
			t.Fatalf("%s: tokens %v", tc.name, c.Tokens)
		}
	}
	if _, err := parseContextObservation([]byte(`{"version":1,"conversationID":"","tokens":1,"contextWindow":2,"observedAt":1}`), ""); err == nil {
		t.Fatal("reading accepted without a known conversation")
	}
}


// fakePi runs script as the pi CLI. It never contacts a model service.
func fakePi(t *testing.T, script string) {
	t.Helper()
	fixture := t.TempDir()
	_ = os.WriteFile(filepath.Join(fixture, "shell"), []byte("#!/bin/sh\nexec /bin/sh -c \"$4\"\n"), 0700)
	_ = os.WriteFile(filepath.Join(fixture, "pi"), []byte("#!/bin/sh\n"+script), 0700)
	t.Setenv("SHELL", filepath.Join(fixture, "shell"))
	t.Setenv("PATH", fixture+":"+os.Getenv("PATH"))
}

// The fake writes the line it receives as the next reading, with its own conversation ID.
const fakePiContext = `stty -echo
printf waiting > "$ORCHESTRA_STATUS_FILE"
printf ready
while IFS= read -r line; do
  printf '%s' "$line" | sed "s/CONVERSATION/$ORCHESTRA_SESSION_ID/" > "$ORCHESTRA_CONTEXT_FILE.tmp" && mv "$ORCHESTRA_CONTEXT_FILE.tmp" "$ORCHESTRA_CONTEXT_FILE"
  printf 'wrote\r\n'
done
`

func sessionContext(s *Store, id string) *SessionContext {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, sess, _ := s.sessionLocked(id)
	return sess.Context
}

func TestPiContextReadingFollowsTheConversation(t *testing.T) {
	fakePi(t, fakePiContext)
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	pi := sessionFixture(t, s, p, "pi")
	other := sessionFixture(t, s, p, "pi")
	// A reading left by an earlier launch never describes the new one.
	stale := sessionContextFile(s.runtimeDir, pi.ID)
	_ = os.WriteFile(stale, []byte(`{"version":1,"conversationID":"`+pi.ID+`","model":"","tokens":5,"contextWindow":10,"observedAt":1}`), 0600)
	for _, id := range []string{pi.ID, other.ID} {
		if _, err := s.StartSession(id, false, 80, 24); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, func() bool { return strings.Contains(terminalText(s, id), "ready") })
	}
	if c := sessionContext(s, pi.ID); c != nil {
		t.Fatalf("stale reading shown: %+v", c)
	}
	send := func(id, line string) {
		t.Helper()
		if err := s.WriteTerminal(id, line+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	send(pi.ID, `{"version":1,"conversationID":"CONVERSATION","model":"anthropic/model","tokens":42000,"contextWindow":200000,"observedAt":1000}`)
	send(other.ID, `{"version":1,"conversationID":"CONVERSATION","model":"","tokens":0,"contextWindow":100000,"observedAt":1000}`)
	waitUntil(t, func() bool {
		c := sessionContext(s, pi.ID)
		return c != nil && c.Tokens != nil && *c.Tokens == 42000 && c.Window == 200000 && c.Model == "anthropic/model"
	})
	waitUntil(t, func() bool {
		c := sessionContext(s, other.ID)
		return c != nil && c.Tokens != nil && *c.Tokens == 0 && c.Window == 100000
	})
	// Readings are transient.
	data, err := os.ReadFile(s.path)
	if err != nil || strings.Contains(string(data), "42000") || strings.Contains(string(data), `"context"`) {
		t.Fatalf("context reading persisted: %v", err)
	}
	// Unknown is kept distinct from zero.
	send(pi.ID, `{"version":1,"conversationID":"CONVERSATION","model":"","tokens":null,"contextWindow":200000,"observedAt":2000}`)
	waitUntil(t, func() bool {
		c := sessionContext(s, pi.ID)
		return c != nil && c.Tokens == nil && c.ObservedAt == 2000
	})
	// A reading of another conversation or a malformed one is not presented.
	send(pi.ID, `{"version":1,"conversationID":"previous","model":"","tokens":7,"contextWindow":200000,"observedAt":3000}`)
	waitUntil(t, func() bool { return sessionContext(s, pi.ID) == nil })
	send(pi.ID, `{"version":1,"conversationID":"CONVERSATION","model":"","tokens":5,"contextWindow":200000,"observedAt":4000}`)
	waitUntil(t, func() bool { return sessionContext(s, pi.ID) != nil })
	send(pi.ID, `{"version":1,"conversationID":"CONVERSATION","tokens":-5}`)
	waitUntil(t, func() bool { return sessionContext(s, pi.ID) == nil })
	if c := sessionContext(s, other.ID); c == nil || *c.Tokens != 0 {
		t.Fatalf("another session's reading changed: %+v", c)
	}
	if _, err := s.StopSession(pi.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return !sessionState(s, pi.ID).Running })
	if _, err := os.Stat(stale); !os.IsNotExist(err) || sessionContext(s, pi.ID) != nil {
		t.Fatal("context reading kept after the session ended")
	}
}

func TestOtherAgentsHaveNoContextReading(t *testing.T) {
	fakeAgent(t, `stty -echo
printf ready
printf '{"version":1,"conversationID":"x","model":"","tokens":1,"contextWindow":2,"observedAt":1}' > "$ORCHESTRA_CONTEXT_FILE"
printf 'x' > "$ORCHESTRA_AGENT_ID_FILE"
while IFS= read -r line; do :; done
`)
	s := fixtureStore(t)
	p := workspaceFixture(t, s)
	agent := sessionFixture(t, s, p, "claude")
	if _, err := s.StartSession(agent.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return sessionState(s, agent.ID).AgentSessionID == "x" })
	if c := sessionContext(s, agent.ID); c != nil {
		t.Fatalf("unsupported agent reported context: %+v", c)
	}
}

func TestBackgroundPiContextReconnects(t *testing.T) {
	fakePi(t, fakePiContext)
	s, path := backgroundStore(t)
	p := workspaceFixture(t, s)
	pi := sessionFixture(t, s, p, "pi")
	if _, err := s.StartSession(pi.ID, false, 80, 24); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return strings.Contains(terminalText(s, pi.ID), "ready") })
	if err := s.WriteTerminal(pi.ID, `{"version":1,"conversationID":"CONVERSATION","model":"","tokens":900,"contextWindow":1000,"observedAt":1}`+"\n"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return sessionContext(s, pi.ID) != nil })
	stale := sessionContextFile(s.runtimeDir, "ended-session")
	_ = os.WriteFile(stale, []byte("{}"), 0600)
	_ = os.WriteFile(stale+".1.tmp", []byte("{}"), 0600)
	shutdownAndWait(t, s)

	reopened := openBackground(t, path)
	t.Cleanup(func() { shutdownAndWait(t, reopened) })
	for _, name := range []string{stale, stale + ".1.tmp"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("stale context file survived reconnect: %s", name)
		}
	}
	waitUntil(t, func() bool {
		c := sessionContext(reopened, pi.ID)
		return c != nil && c.Tokens != nil && *c.Tokens == 900
	})
}

func tokenCount(v int64) *int64 { return &v }
