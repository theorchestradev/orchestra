package browser

import (
	"fmt"
	"testing"
	"time"
)

// Events reach the handler in the order the platform sent them, off the UI thread.
func TestEventsArriveInOrder(t *testing.T) {
	got := make(chan Event, 10)
	SetHandler(func(e Event) { got <- e })
	defer SetHandler(nil)
	for i := range 5 {
		emit(Event{ID: "b", Kind: "state", URL: fmt.Sprint(i)})
	}
	for i := range 5 {
		select {
		case e := <-got:
			if e.URL != fmt.Sprint(i) {
				t.Fatalf("event %d arrived as %q", i, e.URL)
			}
		case <-time.After(time.Second):
			t.Fatal("event not delivered")
		}
	}
}
