package trace

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"unicode/utf8"
)

// TestAppendJSONMatchesEncoder checks that the hand-written encoder writes
// the same bytes as encoding/json, empty fields and escapes included. For
// invalid UTF-8, encoding/json writes U+FFFD as the escape \ufffd in older
// versions of Go and as the character itself in newer ones; the encoder
// always writes the character, so there the check is that both outputs are
// valid JSON that decodes to the same record.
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
		got := appendJSON(nil, r)
		if !validUTF8(r) {
			if !utf8.Valid(got) {
				t.Errorf("record %+v: output is not valid UTF-8: %q", r, got)
				continue
			}
			var g, w jsonRecord
			if err := json.Unmarshal(got, &g); err != nil {
				t.Errorf("record %+v: invalid JSON %s: %v", r, got, err)
				continue
			}
			if err := json.Unmarshal(want.Bytes(), &w); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("record %+v:\n got  %s\n want %s", r, got, want.Bytes())
			}
			continue
		}
		if !bytes.Equal(got, want.Bytes()) {
			t.Errorf("record %+v:\n got  %s\n want %s", r, got, want.Bytes())
		}
	}
}

// validUTF8 tells whether every string of r is valid UTF-8.
func validUTF8(r jsonRecord) bool {
	for _, s := range append([]string{r.Kind, r.Level, r.Node, r.From, r.To,
		r.Payload, r.PayloadType, r.Name, r.Text}, r.Nodes...) {
		if !utf8.ValidString(s) {
			return false
		}
	}
	return true
}
