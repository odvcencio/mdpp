package mdpp

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"
)

// DefaultFrontmatterLimit is the default maximum number of bytes scanned
// from the start of the input for a frontmatter block.
const DefaultFrontmatterLimit = 256 << 10

var (
	// ErrFrontmatterLimit means an opener was found but no closer fit in the byte limit.
	ErrFrontmatterLimit = errors.New("frontmatter exceeds byte limit")
	// ErrMalformedFrontmatter means a closed block does not contain a single YAML mapping.
	ErrMalformedFrontmatter = errors.New("malformed YAML frontmatter")
)

// FrontmatterBlock describes a closed frontmatter block. YAML includes the
// line ending before the closing delimiter. All spans use original bytes.
type FrontmatterBlock struct {
	Opening ByteSpan
	YAML    ByteSpan
	Closing ByteSpan
	Body    ByteSpan
	Values  map[string]any
}

// ReadFrontmatter reads YAML metadata from a leading fenced block without
// parsing the rest of the document. A zero or negative limit selects
// DefaultFrontmatterLimit. A nil block and nil error means there is no closed
// block. A malformed closed block is returned with ErrMalformedFrontmatter so
// callers can locate it. The opener and closer are unindented --- lines.
func ReadFrontmatter(source []byte, limit int) (*FrontmatterBlock, error) {
	const bom = "\xef\xbb\xbf"
	start := 0
	if bytes.HasPrefix(source, []byte(bom)) {
		start = len(bom)
	}
	rest := source[start:]
	if !bytes.HasPrefix(rest, []byte("---")) ||
		len(rest) > 3 && bytes.IndexByte([]byte(" \t\r\n"), rest[3]) < 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = DefaultFrontmatterLimit
	}
	window := source[:min(limit, len(source))]
	if len(window) < start {
		return nil, ErrFrontmatterLimit
	}
	marker, openEnd, complete := frontmatterLine(window, start, len(source))
	if !complete {
		return nil, ErrFrontmatterLimit
	}
	if !marker || openEnd == len(source) {
		return nil, nil
	}
	for at := openEnd; at < len(window); {
		marker, next, complete := frontmatterLine(window, at, len(source))
		if !complete {
			break
		}
		if !marker {
			at = next
			continue
		}
		block := &FrontmatterBlock{
			Opening: ByteSpan{start, openEnd},
			YAML:    ByteSpan{openEnd, at},
			Closing: ByteSpan{at, next},
			Body:    ByteSpan{next, len(source)},
		}
		var err error
		_, block.Values, err = decodeFrontmatter(source[openEnd:at])
		return block, err
	}
	if len(window) < len(source) {
		return nil, ErrFrontmatterLimit
	}
	return nil, nil
}

// decodeFrontmatter validates one YAML mapping and retains its syntax tree for
// callers that need the source ranges of individual values.
func decodeFrontmatter(body []byte) (*yaml.Node, map[string]any, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(body))
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if err == io.EOF {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("%w: %v", ErrMalformedFrontmatter, err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, nil, ErrMalformedFrontmatter
	}
	var values map[string]any
	if err := document.Decode(&values); err != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrMalformedFrontmatter, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, nil, ErrMalformedFrontmatter
	}
	return document.Content[0], values, nil
}

func frontmatterLine(window []byte, start, sourceSize int) (marker bool, next int, complete bool) {
	rest := window[start:]
	i := bytes.IndexAny(rest, "\r\n")
	if i < 0 {
		return bytes.Equal(bytes.TrimRight(rest, " \t"), []byte("---")), len(window), len(window) == sourceSize
	}
	next = start + i + 1
	if rest[i] == '\r' {
		if next == len(window) && next < sourceSize {
			return false, next, false
		}
		if next < len(window) && window[next] == '\n' {
			next++
		}
	}
	return bytes.Equal(bytes.TrimRight(rest[:i], " \t"), []byte("---")), next, true
}
