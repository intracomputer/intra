// Command delegatestub is a plug-in program for the hub's delegation tests: it
// serves browser.run and, from inside that call, calls one route back into
// the hub as the caller, under the handle the hub issued for the call. Its
// answer says what the hub decided and how many times it was entered, so a test
// can hold the hub to the scope it grants and to never routing a program's own
// call back into it. It carries the caller's own token nowhere and never logs a
// handle.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"
)

// stubCall is what a test asks the stub to do, in the outer call's params.
type stubCall struct {
	Probe  string          `json:"probe"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Handle string          `json:"handle"`
}

type stubEnvelope struct {
	ID       json.RawMessage `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	Delegate string          `json:"delegate"`
	Caller   json.RawMessage `json:"caller"`
}

func main() {
	hubURL := os.Getenv("INTRA_HUB_URL")
	said, _ := io.ReadAll(os.Stdin)
	token := string(said)
	handleFile := os.Getenv("STUB_HANDLE")
	sets := []byte(`{"sets":[{"set":"browser","version":"0.1.0","routes":["browser.run"]}]}`)
	socket := os.Getenv("INTRA_SOCKET")
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	// entered counts the calls this program served: a route it serves itself
	// that came back to it would make it answer twice.
	var entered atomic.Int64
	http.HandleFunc("/rpc", func(w http.ResponseWriter, r *http.Request) {
		var env stubEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, "not JSON", http.StatusBadRequest)
			return
		}
		w.Header().Set("content-type", "application/json")
		if env.Method != "program.routes" {
			entered.Add(1)
		}
		answer := func(v any) {
			if m, ok := v.(map[string]any); ok {
				m["entries"] = entered.Load()
			}
			raw, _ := json.Marshal(v)
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", env.ID, raw)
		}
		if env.Method == "program.routes" {
			raw, _ := json.Marshal(json.RawMessage(sets))
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", env.ID, raw)
			return
		}
		var in stubCall
		_ = json.Unmarshal(env.Params, &in)
		handle := env.Delegate
		if in.Handle != "" {
			handle = in.Handle
		}
		if in.Probe == "stored" && handleFile != "" {
			raw, err := os.ReadFile(handleFile)
			if err != nil {
				answer(map[string]any{"probed": in.Method, "ok": false, "code": 0, "message": "no stored handle: " + err.Error()})
				return
			}
			handle = string(raw)
		} else if handleFile != "" {
			_ = os.WriteFile(handleFile, []byte(env.Delegate), 0o600)
		}
		params := in.Params
		if len(params) == 0 {
			params = json.RawMessage(`{}`)
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": in.Method, "params": params})
		req, err := http.NewRequest(http.MethodPost, hubURL+"/rpc", bytes.NewReader(body))
		if err != nil {
			answer(map[string]any{"probed": in.Method, "ok": false, "code": 0, "message": err.Error()})
			return
		}
		req.Header.Set("content-type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Intra-Delegate", handle)
		resp, err := client.Do(req)
		if err != nil {
			answer(map[string]any{"probed": in.Method, "ok": false, "code": 0, "message": "hub unreachable: " + err.Error()})
			return
		}
		defer resp.Body.Close()
		var call struct {
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&call); err != nil {
			answer(map[string]any{"probed": in.Method, "ok": false, "code": 0, "message": "answer not JSON: " + err.Error()})
			return
		}
		if call.Error != nil {
			answer(map[string]any{"probed": in.Method, "ok": false, "code": call.Error.Code, "message": call.Error.Message})
			return
		}
		answer(map[string]any{"probed": in.Method, "ok": true, "result": call.Result, "via": "delegated"})
	})
	if err := http.Serve(listener, nil); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}
