package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The pairing command speaks the hub's doors (hub/remote.go): these are their shapes as the hub
// answers them, so a change on either side of the wire fails here or in the hub's own tests.

// pairDoorServer answers every pairing door as the hub does, for the token "person".
func pairDoorServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer person" {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"error":{"message":"only the person may pair a device"}}`)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return server
}

func TestPairDevicesShape(t *testing.T) {
	server := pairDoorServer(t, `{"remote":true,"url":"https://192.168.1.9:7443","fingerprint":"abc123","devices":[{"id":"device-1","name":"iPhone","createdMs":1766000000000}]}`)
	var out bytes.Buffer
	if err := pairDevices(&out, address{URL: server.URL, Token: "person"}); err != nil {
		t.Fatalf("devices: %v", err)
	}
	if !strings.Contains(out.String(), "device-1") || !strings.Contains(out.String(), "iPhone") || strings.Contains(out.String(), "abc123") {
		t.Fatalf("devices printed %q", out.String())
	}
	// A hub that serves no remote door says so, rather than showing an empty list as a puzzle.
	none := pairDoorServer(t, `{"remote":false,"url":"","fingerprint":"","devices":[]}`)
	out.Reset()
	if err := pairDevices(&out, address{URL: none.URL, Token: "person"}); err != nil {
		t.Fatalf("devices: %v", err)
	}
	if !strings.Contains(out.String(), "answers no phone") {
		t.Fatalf("the off door printed %q", out.String())
	}
}

func TestPairRefusals(t *testing.T) {
	server := pairDoorServer(t, `{}`)
	var out bytes.Buffer
	if err := pairDevices(&out, address{URL: server.URL, Token: "nobody"}); err == nil || !strings.Contains(err.Error(), "only the person may pair") {
		t.Fatalf("an agent's look: %v", err)
	}
	// Nothing in a shell opens a way in for another computer.
	for _, words := range [][]string{{}, {"nonsense"}} {
		if err := pair(words, &out); err == nil || !strings.Contains(err.Error(), "usage") {
			t.Fatalf("intra pair %v: %v", words, err)
		}
	}
}

// TestPairUnpairShape proves the id reaches the door's path as it was given, and an unknown one
// is refused in words.
func TestPairUnpairShape(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		seen = r.URL.Path
		_, _ = io.WriteString(w, `{"revoked":true}`)
	}))
	t.Cleanup(server.Close)
	var out bytes.Buffer
	if err := pairUnpair(&out, address{URL: server.URL, Token: "person"}, "device-1"); err != nil {
		t.Fatalf("unpair: %v", err)
	}
	if seen != "/remote/devices/device-1" {
		t.Fatalf("unpair reached %q", seen)
	}
	unknown := pairDoorServer(t, `{"revoked":false}`)
	if err := pairUnpair(&out, address{URL: unknown.URL, Token: "person"}, "device-2"); err == nil || !strings.Contains(err.Error(), "not paired") {
		t.Fatalf("an unknown device: %v", err)
	}
}
