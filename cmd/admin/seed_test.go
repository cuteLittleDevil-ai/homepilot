package main

import (
	"encoding/json"
	"testing"
)

func TestSeedIndexReceipt(t *testing.T) {
	for _, tc := range []struct {
		body    string
		release int64
		ok      bool
	}{
		{`{"count":101,"release":2}`, 2, true},
		{`{"count":101}`, 0, true},
		{`{"count":101}`, 2, false},
		{`{"count":101,"release":1}`, 2, false},
		{`{"count":100,"release":2}`, 2, false},
		{`{"count":"101","release":2}`, 2, false},
		{`{}`, 0, false},
	} {
		var result map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tc.body), &result); err != nil {
			t.Fatal(err)
		}
		if validSeedIndex(result, tc.release) != tc.ok {
			t.Fatal(tc)
		}
	}
}
