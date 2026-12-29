// Command gostub is a plug-in program in Go for the programs package's tests.
package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	sets, err := os.ReadFile(os.Getenv("STUB_SETS"))
	if err != nil {
		panic(err)
	}
	network, address := "unix", os.Getenv("INTRA_SOCKET")
	if listen := os.Getenv("STUB_LISTEN"); listen != "" {
		network, address = "tcp", listen
	}
	listener, err := net.Listen(network, address)
	if err != nil {
		panic(err)
	}
	if os.Getenv("STUB_CHILD") != "" {
		// A child that inherits this process's stdout/stderr and outlives it,
		// as an agent's CLI may: the hub must still see this leader die.
		child := exec.Command("sleep", "30")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			panic(err)
		}
	}
	if os.Getenv("STUB_IGNORE_TERM") != "" {
		// Stays up through SIGTERM, as a program shutting down its own child
		// past every grace would: only SIGKILL to its group ends it.
		signal.Ignore(syscall.SIGTERM)
	}
	if delay, err := time.ParseDuration(os.Getenv("STUB_TERM_DELAY")); err == nil {
		// Takes this long to end after SIGTERM, as a program shutting down what it started does.
		terms := make(chan os.Signal, 1)
		signal.Notify(terms, syscall.SIGTERM)
		go func() {
			<-terms
			time.Sleep(delay)
			os.Exit(0)
		}()
	}
	if network == "tcp" {
		fmt.Println("http://" + listener.Addr().String())
	}
	http.HandleFunc("POST /rpc", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Text   string `json:"text"`
				N      int    `json:"n"`
				Plugin string `json:"plugin"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		answer := func(result string) {
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", req.ID, result)
		}
		// Hang stand-ins for the recovery tests: STUB_HANG names a method that
		// never answers; STUB_HANG_ONCE is a marker file path — the first
		// echo.say that finds no marker creates it and never answers, later
		// runs (a restarted program) answer normally.
		if os.Getenv("STUB_HANG") == req.Method {
			select {}
		}
		if req.Method == "echo.say" {
			if marker := os.Getenv("STUB_HANG_ONCE"); marker != "" {
				if _, err := os.Stat(marker); os.IsNotExist(err) {
					_ = os.WriteFile(marker, []byte("hung\n"), 0o644)
					select {}
				}
			}
		}
		if delay, err := time.ParseDuration(os.Getenv("STUB_SLOW")); err == nil && req.Method == "echo.say" {
			time.Sleep(delay)
		}
		switch req.Method {
		case "program.routes":
			w.Header().Set("Content-Type", "application/json")
			answer(`{"sets":` + string(sets) + `}`)
		case "echo.say":
			text, _ := json.Marshal(req.Params.Text)
			w.Header().Set("Content-Type", "application/json")
			answer(fmt.Sprintf(`{"text":%s,"pid":%d,"language":"go"}`, text, os.Getpid()))
		case "echo.count":
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Header().Set("Traceparent", r.Header.Get("Traceparent"))
			for n := 1; n <= req.Params.N; n++ {
				fmt.Fprintf(w, `{"jsonrpc":"2.0","method":"event","params":{"call":%s,"event":"number","data":{"n":%d}}}`+"\n", req.ID, n)
			}
			answer(`{"done":true}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"message":"unknown route"}}`+"\n", req.ID)
		}
	})
	panic(http.Serve(listener, nil))
}
