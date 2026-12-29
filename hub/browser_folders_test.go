package main

import (
	"strings"
	"testing"
)

// Pinning goes through the tab: browser.pin is forwarded to the serving browser (the stub
// shell), which answers with the tab; nothing is kept in the Browser House's data.
func TestBrowserPinThroughTab(t *testing.T) {
	t.Parallel()
	run, shell := startBrowserStubIsolation(t, true)

	if got, rerr := browserCall(t, run, run.Person, "browser.pin", `{"tabs":["7"]}`); !strings.Contains(got, `"id":"7"`) || rerr != "" {
		t.Fatalf("pin: %s %s", got, rerr)
	}
	if !shell.saw("browser.pin") {
		t.Fatal("browser.pin was not forwarded to the serving browser")
	}
	if got, rerr := browserCall(t, run, run.Person, "data.list", `{"plugin":"browser","prefix":"pins/"}`); rerr != "" || !strings.Contains(got, `"entries":[]`) {
		t.Fatalf("pin left data of our own behind: %s %s", got, rerr)
	}
	if got, rerr := browserCall(t, run, run.Person, "browser.unpin", `{"tabs":["7"]}`); !strings.Contains(got, `"id":"7"`) || rerr != "" {
		t.Fatalf("unpin: %s %s", got, rerr)
	}
	if !shell.saw("browser.unpin") {
		t.Fatal("browser.unpin was not forwarded to the serving browser")
	}
}
