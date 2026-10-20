package trace

import (
	"bytes"
	"encoding/json"
	"testing"
)

// TestAppendJSONMatchesEncoder checks that the hand-written encoder writes
// the same bytes as encoding/json, empty fields and escapes included.
func TestAppendJSONMatchesEncoder(t *testing.T) {
	strs := []string{"", "N3", `quote " and \ backslash`, "tab\t nl\n cr\r bs\b ff\f nul\x00 esc\x1b",
		"<html> & co", "line\u2028para\u2029", "èà 日本 🙂", "bad \xff utf8 \xc3", "map[N1:true N2:false]"}
	recs := []jsonRecord{
		{},
		{Time: -5, Kind: "RUN", Level: "INFO", Count: 3, Nodes: []string{"A", "B<", ""}},
		{Time: 7, Kind: "MSG_SEND", Level: "DEBUG", Node: "N0", Event: 2, From: "N0", To: "N1", Seq: 4,
			Link: 1, At: 9, Payload: "hello", PayloadType: "string", Name: "deliver", Text: "x"},
	}
	for _, s := range strs {
		recs = append(recs, jsonRecord{Kind: s, Level: s, Node: s, From: s, Payload: s, Text: s, Nodes: []string{s}})
	}
	for _, r := range recs {
		var want bytes.Buffer
		if err := json.NewEncoder(&want).Encode(r); err != nil {
			t.Fatal(err)
		}
		if got := appendJSON(nil, r); !bytes.Equal(got, want.Bytes()) {
			t.Errorf("record %+v:\n got  %s\n want %s", r, got, want.Bytes())
		}
	}
}
