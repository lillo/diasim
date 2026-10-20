// Package trace writes, reads and displays the trace of a simulation: the
// typed records (core.Record) the simulator produces — every start, send,
// delivery, drop, timer, output, crash and adversary action, each with the
// node event that caused it.
//
// # Saving a trace
//
// A trace goes to sinks (core.Sink, SimConfig.Trace); the simulator also
// keeps it in memory (Simulator.Logger().All()) unless
// SimConfig.DiscardTrace is set. JSONWriter is a sink that writes JSON
// Lines, one record per line:
//
//	w, _ := trace.CreateJSONFile("run.jsonl.gz") // compressed: the name ends in .gz
//	sim := core.New(core.SimConfig{..., Trace: []core.Sink{w}})
//	sim.Run()
//	w.Close()
//
// A trace is large (about 170 bytes per record, three records per message);
// compressed it is about twenty times smaller, and takes about half as long
// again to write.
//
// Each line holds the record's fields: "t" (time), "kind", "level",
// "node", "event" (the node event that caused it), "from", "to" (nodes by
// name), "seq"
// (with "from", the message id sender#seq), "link", "at" (a delivery or
// firing time), "payload" and "payload_type" (as text), "name", "text",
// "count"; empty fields are omitted. Payloads are written as text with
// their Go type: they come back as text, which is what a person or a tool
// needs, and what a replay compares (core.DecisionsFrom accepts a trace
// read back from JSON). The first record, RUN, also lists the names of the
// nodes in ID order ("nodes"): the reader maps names back to IDs with it.
//
// # Reading a trace
//
// ReadJSON and ReadJSONFile (compressed if the name ends in .gz) read a
// JSON Lines trace back. Steps groups the
// records by step — a node event with everything it caused — and
// WriteSteps prints them for people, selected by a Filter (one node, one
// message, a time window, a minimum level):
//
//	recs, _ := trace.ReadJSONFile("run.jsonl")
//	trace.WriteSteps(os.Stdout, recs, trace.Filter{Node: "N3"})  // by name
//
// The command cmd/trace does the same from the command line. Counter is a
// sink that only counts the records of each kind (campaigns use it to
// count messages without keeping the trace).
package trace

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"strings"

	"github.com/lillo/diasim/pkg/core"
)

// jsonRecord is the JSON Lines form of a record. Payloads and values are
// written as text with their Go type: an arbitrary Go value cannot be read
// back, and the text is what a person or a tool inspecting the trace needs.
type jsonRecord struct {
	Time        int64    `json:"t"`
	Kind        string   `json:"kind"`
	Level       string   `json:"level"`
	Count       int32    `json:"count,omitempty"`
	Nodes       []string `json:"nodes,omitempty"`
	Node        string   `json:"node,omitempty"`
	Event       int64    `json:"event,omitempty"`
	From        string   `json:"from,omitempty"`
	To          string   `json:"to,omitempty"`
	Seq         int64    `json:"seq,omitempty"`
	Link        int64    `json:"link,omitempty"`
	At          int64    `json:"at,omitempty"`
	Payload     string   `json:"payload,omitempty"`
	PayloadType string   `json:"payload_type,omitempty"`
	Name        string   `json:"name,omitempty"`
	Text        string   `json:"text,omitempty"`
}

// name is the name of a node, "" for NoNode (omitted from the JSON).
func name(ns core.Nodes, id core.NodeID) string {
	if id == core.NoNode {
		return ""
	}
	return ns.Name(id)
}

func toJSON(r core.Record, ns core.Nodes) jsonRecord {
	j := jsonRecord{
		Time: r.Time, Kind: r.Kind.String(), Level: r.Level.String(), Count: r.Count,
		Node: name(ns, r.Node), Event: r.Event, From: name(ns, r.From), To: name(ns, r.To),
		Seq: r.Seq, Link: r.Link, At: r.At, Name: r.Name, Text: r.Text,
	}
	if nodes, ok := r.Payload.(core.Nodes); ok && r.Kind == core.KindRun {
		j.Nodes = nodes.Names()
	} else if r.Payload != nil {
		j.Payload, j.PayloadType = ns.Sprint(r.Payload), reflect.TypeOf(r.Payload).String() // as %T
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

// id is the ID of a node name, NoNode for "".
func id(ns core.Nodes, name string) (core.NodeID, error) {
	if name == "" {
		return core.NoNode, nil
	}
	if id, ok := ns.Lookup(name); ok {
		return id, nil
	}
	return core.NoNode, fmt.Errorf("unknown node %q (no RUN record with the nodes before it?)", name)
}

func fromJSON(j jsonRecord, ns core.Nodes) (core.Record, error) {
	r := core.Record{
		Time: j.Time, Kind: core.ParseKind(j.Kind), Level: parseLevel(j.Level), Count: j.Count,
		Event: j.Event, Seq: j.Seq, Link: j.Link, At: j.At, Name: j.Name, Text: j.Text,
	}
	var err error
	for _, f := range []struct {
		dst  *core.NodeID
		name string
	}{{&r.Node, j.Node}, {&r.From, j.From}, {&r.To, j.To}} {
		if *f.dst, err = id(ns, f.name); err != nil {
			return r, err
		}
	}
	if r.Kind == core.KindRun {
		r.Payload = ns
	} else if j.PayloadType != "" {
		r.Payload = j.Payload // the text of the payload
	}
	return r, nil
}

// Counter is a sink that counts the records of each kind.
type Counter map[core.Kind]int

// Emit implements core.Sink.
func (c Counter) Emit(r core.Record) { c[r.Kind]++ }

// JSONWriter is a sink that writes each record as one JSON object per line.
type JSONWriter struct {
	ns   core.Nodes // from the RUN record
	w    *bufio.Writer
	c    []io.Closer // closed in order by Close
	line []byte      // reused for each record
	err  error
}

// NewJSONWriter writes the trace to w (buffered: call Close or Flush at
// the end of the run). If w is an io.Closer, Close closes it.
func NewJSONWriter(w io.Writer) *JSONWriter {
	jw := &JSONWriter{w: bufio.NewWriter(w)}
	if c, ok := w.(io.Closer); ok {
		jw.c = []io.Closer{c}
	}
	return jw
}

// CreateJSONFile creates the file path and writes the trace to it,
// compressed with gzip if the name ends in .gz. Close closes the file.
func CreateJSONFile(path string) (*JSONWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	if !strings.HasSuffix(path, ".gz") {
		return NewJSONWriter(f), nil
	}
	gz := gzip.NewWriter(f)
	jw := NewJSONWriter(gz) // closes gz first
	jw.c = append(jw.c, f)
	return jw, nil
}

// Emit implements core.Sink.
func (w *JSONWriter) Emit(r core.Record) {
	if nodes, ok := r.Payload.(core.Nodes); ok && r.Kind == core.KindRun {
		w.ns = nodes
	}
	if w.err == nil {
		w.line = appendJSON(w.line[:0], toJSON(r, w.ns))
		_, w.err = w.w.Write(w.line)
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
	for _, c := range w.c {
		if cerr := c.Close(); err == nil {
			err = cerr
		}
	}
	return err
}

// ReadJSON reads a JSON Lines trace. Payloads come back as their text.
func ReadJSON(r io.Reader) ([]core.Record, error) {
	var out []core.Record
	var ns core.Nodes
	dec := json.NewDecoder(r)
	for {
		var j jsonRecord
		if err := dec.Decode(&j); err == io.EOF {
			return out, nil
		} else if err != nil {
			return out, fmt.Errorf("trace: record %d: %w", len(out)+1, err)
		}
		if j.Kind == core.KindRun.String() {
			ns = core.NewNodes(j.Nodes...)
		}
		rec, err := fromJSON(j, ns)
		if err != nil {
			return out, fmt.Errorf("trace: record %d: %w", len(out)+1, err)
		}
		out = append(out, rec)
	}
}

// ReadJSONFile reads a JSON Lines trace from a file, compressed with gzip
// if the name ends in .gz.
func ReadJSONFile(path string) ([]core.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !strings.HasSuffix(path, ".gz") {
		return ReadJSON(f)
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	return ReadJSON(gz)
}
