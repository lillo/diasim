// Package trace writes, reads and displays the trace of a simulation: the
// typed records (core.Record) the simulator produces.
//
//	f, _ := os.Create("run.jsonl")
//	w := trace.NewJSONWriter(f)
//	sim := core.New(core.SimConfig{..., Trace: []core.Sink{w}})
//	sim.Run()
//	w.Close()
//
//	recs, _ := trace.ReadJSONFile("run.jsonl")
//	trace.WriteSteps(os.Stdout, recs, trace.Filter{Node: "N3"})
package trace

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"diasim/pkg/core"
)

// jsonRecord is the JSON Lines form of a record. Payloads and values are
// written as text with their Go type: an arbitrary Go value cannot be read
// back, and the text is what a person or a tool inspecting the trace needs.
type jsonRecord struct {
	Time        int64  `json:"t"`
	Kind        string `json:"kind"`
	Level       string `json:"level"`
	Count       int32  `json:"count,omitempty"`
	Node        string `json:"node,omitempty"`
	Event       int64  `json:"event,omitempty"`
	From        string `json:"from,omitempty"`
	To          string `json:"to,omitempty"`
	Seq         int64  `json:"seq,omitempty"`
	Link        int64  `json:"link,omitempty"`
	At          int64  `json:"at,omitempty"`
	Payload     string `json:"payload,omitempty"`
	PayloadType string `json:"payload_type,omitempty"`
	Name        string `json:"name,omitempty"`
	Text        string `json:"text,omitempty"`
}

func toJSON(r core.Record) jsonRecord {
	j := jsonRecord{
		Time: r.Time, Kind: r.Kind.String(), Level: r.Level.String(), Count: r.Count,
		Node: string(r.Node), Event: r.Event, From: string(r.From), To: string(r.To),
		Seq: r.Seq, Link: r.Link, At: r.At, Name: r.Name, Text: r.Text,
	}
	if r.Payload != nil {
		j.Payload, j.PayloadType = fmt.Sprintf("%v", r.Payload), fmt.Sprintf("%T", r.Payload)
	}
	return j
}

func parseLevel(s string) core.Level {
	switch s {
	case "DEBUG":
		return core.LevelDebug
	case "WARN":
		return core.LevelWarn
	}
	return core.LevelInfo
}

func fromJSON(j jsonRecord) core.Record {
	r := core.Record{
		Time: j.Time, Kind: core.ParseKind(j.Kind), Level: parseLevel(j.Level), Count: j.Count,
		Node: core.NodeID(j.Node), Event: j.Event, From: core.NodeID(j.From), To: core.NodeID(j.To),
		Seq: j.Seq, Link: j.Link, At: j.At, Name: j.Name, Text: j.Text,
	}
	if j.PayloadType != "" {
		r.Payload = j.Payload // the text of the payload
	}
	return r
}

// Counter is a sink that counts the records of each kind.
type Counter map[core.Kind]int

// Emit implements core.Sink.
func (c Counter) Emit(r core.Record) { c[r.Kind]++ }

// JSONWriter is a sink that writes each record as one JSON object per line.
type JSONWriter struct {
	w   *bufio.Writer
	c   io.Closer
	enc *json.Encoder
	err error
}

// NewJSONWriter writes the trace to w (buffered: call Close or Flush at
// the end of the run). If w is an io.Closer, Close closes it.
func NewJSONWriter(w io.Writer) *JSONWriter {
	bw := bufio.NewWriter(w)
	jw := &JSONWriter{w: bw, enc: json.NewEncoder(bw)}
	if c, ok := w.(io.Closer); ok {
		jw.c = c
	}
	return jw
}

// Emit implements core.Sink.
func (w *JSONWriter) Emit(r core.Record) {
	if w.err == nil {
		w.err = w.enc.Encode(toJSON(r))
	}
}

// Flush writes the buffered records and returns the first error met.
func (w *JSONWriter) Flush() error {
	if err := w.w.Flush(); w.err == nil {
		w.err = err
	}
	return w.err
}

// Close flushes and closes the underlying writer, if it is a closer.
func (w *JSONWriter) Close() error {
	err := w.Flush()
	if w.c != nil {
		if cerr := w.c.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// ReadJSON reads a JSON Lines trace. Payloads come back as their text.
func ReadJSON(r io.Reader) ([]core.Record, error) {
	var out []core.Record
	dec := json.NewDecoder(r)
	for {
		var j jsonRecord
		if err := dec.Decode(&j); err == io.EOF {
			return out, nil
		} else if err != nil {
			return out, fmt.Errorf("trace: record %d: %w", len(out)+1, err)
		}
		out = append(out, fromJSON(j))
	}
}

// ReadJSONFile reads a JSON Lines trace from a file.
func ReadJSONFile(path string) ([]core.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ReadJSON(f)
}
