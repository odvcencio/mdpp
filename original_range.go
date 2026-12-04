package mdpp

import (
	"bytes"
	"sort"
)

// ByteSpan is a half-open byte interval in the original Markdown input.
type ByteSpan struct {
	Start int
	End   int
}

// OriginalSourceMap translates normalized document offsets to the original
// input. It stores one offset for each CRLF and can be reused for all ranges
// in the document.
type OriginalSourceMap struct {
	crlfEnds   []int
	sourceSize int
	inputSize  int
}

// OriginalSourceMap validates original against Document.Source after
// normalizing its line endings and allowing for the parser's final LF.
// Pass the same bytes given to Parse. Inputs that differ only in line
// endings can normalize to the same source.
func (d *Document) OriginalSourceMap(original []byte) (*OriginalSourceMap, bool) {
	if d == nil {
		return nil, false
	}
	m := &OriginalSourceMap{sourceSize: len(d.Source), inputSize: len(original)}
	at := 0
	for i := 0; i < len(original); i++ {
		b := original[i]
		if b == '\r' {
			b = '\n'
			if i+1 < len(original) && original[i+1] == '\n' {
				m.crlfEnds = append(m.crlfEnds, at+1)
				i++
			}
		}
		if at == len(d.Source) || d.Source[at] != b {
			return nil, false
		}
		at++
	}
	if at != len(d.Source) &&
		(at+1 != len(d.Source) || d.Source[at] != '\n' || bytes.HasSuffix(d.Source[:at], []byte("\n"))) {
		return nil, false
	}
	return m, true
}

// Span maps a positioned Range in Document.Source to original byte
// offsets. The synthesized final LF, when present, maps to end of input.
func (m *OriginalSourceMap) Span(r Range) (ByteSpan, bool) {
	if m == nil || r.StartLine == 0 || r.StartByte < 0 || r.EndByte < r.StartByte || r.EndByte > m.sourceSize {
		return ByteSpan{}, false
	}
	return ByteSpan{m.offset(r.StartByte), m.offset(r.EndByte)}, true
}

func (m *OriginalSourceMap) offset(at int) int {
	extra := sort.Search(len(m.crlfEnds), func(i int) bool { return m.crlfEnds[i] > at })
	return min(at+extra, m.inputSize)
}

// OriginalRange maps r to byte offsets in the input given to Parse. Use
// OriginalSourceMap to validate the input once when translating many ranges.
func (d *Document) OriginalRange(original []byte, r Range) (start, end int, ok bool) {
	m, ok := d.OriginalSourceMap(original)
	if !ok {
		return 0, 0, false
	}
	span, ok := m.Span(r)
	return span.Start, span.End, ok
}
