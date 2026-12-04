package lsp

import (
	"bufio"
	"fmt"
	"strings"
	"testing"
)

func TestReadFramedMessageBoundsInput(t *testing.T) {
	for _, tc := range []struct{ name, raw, want string }{
		{"body", fmt.Sprintf("Content-Length: %d\r\n\r\n", maxFrameBodyBytes+1), "body exceeds"},
		{"header line", strings.Repeat("x", maxFrameHeaderBytes+1), "header exceeds"},
		{"many headers", strings.Repeat("X: y\r\n", maxFrameHeaderBytes), "header exceeds"},
		{"duplicate length", "Content-Length: 1\r\nContent-Length: 2\r\n\r\n", "duplicate Content-Length"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readFramedMessage(bufio.NewReader(strings.NewReader(tc.raw)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
