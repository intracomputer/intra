package main

import (
	"testing"
)

func TestTopKeyFindsTheAnswerKindWithoutDecoding(t *testing.T) {
	t.Parallel()
	for msg, want := range map[string]string{
		`{"jsonrpc":"2.0","id":1,"result":{"error":1}}`:                    "result",
		`{"id":"x\"error\"","error":{"code":1}}`:                           "error",
		`{"jsonrpc":"2.0","method":"event","params":{"result":1}}`:         "method",
		`{ "id" : {"error":[1,{"result":2}]} , "error" : {"message":"x"}}`: "error",
	} {
		if got := topKey([]byte(msg)); got != want {
			t.Errorf("%s: %q, want %q", msg, got, want)
		}
	}
}
