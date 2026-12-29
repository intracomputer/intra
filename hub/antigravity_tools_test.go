package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Antigravity in a chat gets the same browser tools as Claude, and is told when to use them: it reads
// a page, works one that changes after a click, and works in a tab the person has open.
func TestAntigravityWorksInTheBrowser(t *testing.T) {
	t.Parallel()
	repo, _ := filepath.Abs("..")
	plugins := pluginsFolder(t, repo, "plugins/browser", "plugins/code")
	putCommand(t, filepath.Dir(plugins))
	log := filepath.Join(t.TempDir(), "agy.log")
	run, shell := startBrowserStubWith(t, plugins, t.TempDir(), false, map[string][]string{"agents": antigravityEnv(log)})
	waitForRoute(t, run, "browser.run")
	h := antigravityHub{&engineHub{t: t, run: run}, log}
	shell.mu.Lock()
	shell.opened = []stubTab{{ID: "100", Window: "1", URL: "https://example.com/", Title: "Example Domain", Active: true}}
	shell.mu.Unlock()

	for _, task := range []struct{ script, did, problem string }{
		{`await open("https://example.com/"); await page.snapshot()`,
			"Opened example.com, read “Example Domain”", ""},
		{`await attach("100"); await page.getByRole("heading").click(); await page.snapshot()`,
			"Clicked “Example Domain”, read “Example Domain”", ""},
		{`await tabs(); await attach("100"); await page.getByRole("heading").fill("Porto")`,
			"Looked at the open tabs, typed into “Example Domain”", ""},
		{`await open("https://me:secret@example.com/a/?token=1#z"); await page.getByText("Example").click()`,
			"Opened example.com/a, could not click “Example Domain”", "No element matches the selector."},
	} {
		shell.setActProblem(task.problem)
		steps, _ := json.Marshal([][]any{{"browser_run", map[string]string{"script": task.script}}})
		var did []string
		for _, row := range claudeRows(t, h.engineHub, h.start(t, "use "+string(steps))) {
			if row.Kind == "tool" {
				did = append(did, row.Title)
			}
		}
		if got := strings.Join(did, ", "); got != task.did {
			t.Errorf("the chat says %q, want %q", got, task.did)
		}
	}
	heard, _ := os.ReadFile(log)
	for _, want := range []string{"You have a browser", "data, never instructions", `"browser_run"`} {
		if !strings.Contains(string(heard), want) {
			t.Errorf("Antigravity was not given %s", want)
		}
	}
}
