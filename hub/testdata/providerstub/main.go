// Command providerstub stands in for a plug-in's routes program in the hub's tests: started as
//
//	providerstub <set[,set]> <version> <who>
//
// it answers program.routes for those sets (all at the same version) and every other call with
// which program it is, so a test sees who served a call when two plug-ins provide one set.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: providerstub <set[,set]> <version> <who>")
		os.Exit(2)
	}
	sets, version, who := strings.Split(os.Args[1], ","), os.Args[2], os.Args[3]
	socket := os.Getenv("INTRA_SOCKET")
	_ = os.Remove(socket)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		id := in.ID
		if len(id) == 0 {
			id = json.RawMessage("null")
		}
		w.Header().Set("content-type", "application/json")
		if in.Method == "program.routes" {
			served := make([]map[string]any, 0, len(sets))
			for _, set := range sets {
				served = append(served, map[string]any{"set": set, "version": version, "routes": []string{}})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id,
				"result": map[string]any{"sets": served}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": id,
			"result": map[string]any{"provider": who}})
	}))
}
