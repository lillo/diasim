package trace

import (
	"strconv"
	"unicode/utf8"
)

// appendJSON appends the JSON form of j and a newline to b: the same bytes
// as encoding/json's Encoder, without reflection (writing a trace is the
// bulk of the cost of a large run that saves it).
func appendJSON(b []byte, j jsonRecord) []byte {
	b = append(b, `{"t":`...)
	b = strconv.AppendInt(b, j.Time, 10)
	b = appendField(b, "kind", j.Kind, true)
	b = appendField(b, "level", j.Level, true)
	b = appendInt(b, "count", int64(j.Count))
	if len(j.Nodes) > 0 {
		b = append(b, `,"nodes":[`...)
		for i, n := range j.Nodes {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, n)
		}
		b = append(b, ']')
	}
	b = appendField(b, "node", j.Node, false)
	b = appendInt(b, "event", j.Event)
	b = appendField(b, "from", j.From, false)
	b = appendField(b, "to", j.To, false)
	b = appendInt(b, "seq", j.Seq)
	b = appendInt(b, "link", j.Link)
	b = appendInt(b, "at", j.At)
	b = appendField(b, "payload", j.Payload, false)
	b = appendField(b, "payload_type", j.PayloadType, false)
	b = appendField(b, "name", j.Name, false)
	b = appendField(b, "text", j.Text, false)
	return append(b, "}\n"...)
}

// appendInt appends the field key: v, omitted if v is 0 (omitempty).
func appendInt(b []byte, key string, v int64) []byte {
	if v == 0 {
		return b
	}
	b = append(b, `,"`...)
	b = append(b, key...)
	b = append(b, `":`...)
	return strconv.AppendInt(b, v, 10)
}

// appendField appends the field key: s, omitted if s is empty unless always.
func appendField(b []byte, key, s string, always bool) []byte {
	if s == "" && !always {
		return b
	}
	b = append(b, `,"`...)
	b = append(b, key...)
	b = append(b, `":`...)
	return appendString(b, s)
}

const hex = "0123456789abcdef"

// appendString appends s as a JSON string, escaped as encoding/json does:
// quotes, backslashes and control characters; <, > and & (HTML-safe);
// U+2028 and U+2029; invalid UTF-8 becomes U+FFFD, written as the character
// (as encoding/json does in recent versions of Go; older ones write \ufffd).
func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if c >= ' ' && c != '"' && c != '\\' && c != '<' && c != '>' && c != '&' {
				i++
				continue
			}
			b = append(b, s[start:i]...)
			switch c {
			case '"', '\\':
				b = append(b, '\\', c)
			case '\b':
				b = append(b, '\\', 'b')
			case '\f':
				b = append(b, '\\', 'f')
			case '\n':
				b = append(b, '\\', 'n')
			case '\r':
				b = append(b, '\\', 'r')
			case '\t':
				b = append(b, '\\', 't')
			default:
				b = append(b, '\\', 'u', '0', '0', hex[c>>4], hex[c&0xf])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b = append(b, s[start:i]...)
			b = append(b, `�`...)
			i += size
			start = i
			continue
		}
		if r == ' ' || r == ' ' {
			b = append(b, s[start:i]...)
			b = append(b, '\\', 'u', '2', '0', '2', hex[r&0xf])
			i += size
			start = i
			continue
		}
		i += size
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}
