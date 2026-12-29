package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The window reads every answer of providers.list, from the first to the last, as the programs installed on this Mac
// give them: a new version of one may say a word nobody here has heard of. By hand, for it asks the person's own programs:
//
//	INTRA_REAL_PROVIDERS=1 scripts/hub-tests.sh TheWindowReadsTheRealProviders
//
// What they answer holds the person's address, so it stays in the test's folder and no failure prints it.
func TestTheWindowReadsTheRealProviders(t *testing.T) {
	if os.Getenv("INTRA_REAL_PROVIDERS") == "" {
		t.Skip("by hand: INTRA_REAL_PROVIDERS=1")
	}
	person, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"INTRA_AGENTS_MOCK=", "HOME=" + person.HomeDir}
	for name, command := range map[string]string{"CLAUDE": "claude", "CODEX": "codex", "OPENCODE": "opencode", "ANTIGRAVITY": "agy", "KIRO": "kiro-cli", "CURSOR": "cursor-agent", "FX": "fx", "MUSE": "muse", "PI": "pi"} {
		if real, err := exec.LookPath(command); err == nil {
			env = append(env, "INTRA_"+name+"_BINARY="+real)
		}
	}
	h := startEngineHubEnv(t, map[string][]string{"agents": env})
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.run.URL+"/rpc", strings.NewReader(`{"jsonrpc":"2.0","id":7,"method":"providers.list","params":{"watch":true}}`))
	req.Header.Set("Authorization", "Bearer "+h.run.Person)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var seen bytes.Buffer
	answers, checked := 0, false
	for lines := bufio.NewReader(resp.Body); !checked; {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			t.Fatalf("after %d answers a provider was still being checked: %v", answers, err)
		}
		var said struct {
			Params struct{ Data json.RawMessage }
		}
		var list struct {
			Providers []struct {
				ID                  string
				Installed, SignedIn *bool
				Models              []struct{ Levels []string }
			}
		}
		if json.Unmarshal(line, &said) != nil || json.Unmarshal(said.Params.Data, &list) != nil || len(list.Providers) == 0 {
			continue
		}
		answers++
		seen.Write(said.Params.Data)
		seen.WriteByte('\n')
		checked = true
		for _, one := range list.Providers {
			checked = checked && (one.Installed != nil && !*one.Installed || one.SignedIn != nil)
		}
		if checked {
			for _, one := range list.Providers {
				words := map[string]bool{}
				for _, model := range one.Models {
					for _, level := range model.Levels {
						words[level] = true
					}
				}
				t.Logf("%s: %d models, levels %v", strings.SplitN(one.ID, ":", 2)[0], len(one.Models), words)
			}
		}
	}
	file := filepath.Join(t.TempDir(), "answers.ndjson")
	if err := os.WriteFile(file, seen.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	read := exec.Command("scripts/blood.sh", "test", "ui", "hub", "-k", "every answer about the providers")
	read.Dir = ".."
	read.Env = append(os.Environ(), "INTRA_PROVIDERS_SEEN="+file)
	if out, err := read.CombinedOutput(); err != nil {
		t.Fatalf("the window cannot read one of %d answers: %v\n%s", answers, err, out)
	}
	t.Logf("the window reads all %d answers", answers)
}
