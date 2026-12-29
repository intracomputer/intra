// Command samplestub is a whole small plug-in program for the hub's tests: sample.add refuses an
// empty title and writes the item into the plug-in's own data through the hub, as the plug-in.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
)

type message map[string]any

func main() {
	said, _ := io.ReadAll(os.Stdin)
	token = string(said)
	listener, err := net.Listen("unix", os.Getenv("INTRA_SOCKET"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_ = http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct{ Title, Body string }
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		answer := message{"jsonrpc": "2.0", "id": in.ID}
		switch {
		case in.Method == "program.routes":
			answer["result"] = message{"sets": []message{{"set": "sample", "version": "0.1.0", "routes": []string{"sample.add"}}}}
		case strings.TrimSpace(in.Params.Title) == "":
			answer["error"] = message{"code": -32602, "message": "title: not empty"}
		default:
			item := message{"id": "a", "title": in.Params.Title, "body": in.Params.Body}
			if err := save(item); err != nil {
				answer["error"] = message{"code": -32603, "message": err.Error()}
			} else {
				answer["result"] = message{"item": item}
			}
		}
		w.Header().Set("content-type", "application/json")
		_ = json.NewEncoder(w).Encode(answer)
	}))
}

// The token the hub hands a program: all that its input holds.
var token string

func save(item message) error {
	body, _ := json.Marshal(message{"jsonrpc": "2.0", "id": 1, "method": "data.set",
		"params": message{"key": fmt.Sprintf("items/%s", item["id"]), "value": item}})
	req, err := http.NewRequest(http.MethodPost, os.Getenv("INTRA_HUB_URL")+"/rpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("content-type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var out struct{ Error json.RawMessage }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return err
	}
	if out.Error != nil {
		return fmt.Errorf("data.set: %s", out.Error)
	}
	return nil
}
