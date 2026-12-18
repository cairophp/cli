package main

import (
	"bytes"
	"testing"
)

func TestPrintableWritesControlCharactersAsText(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"line\n", "line\n"},
		{"\x1b]52;c;aGk=\x07x\n", `\x1b]52;c;aGk=\x07x` + "\n"},
		{"a\rb", `a\x0db`},
		{"\u009b2J", `\u009b2J`},
		{"bad \xff", `bad \xff`},
		{"café", "café"},
	} {
		var out bytes.Buffer
		w := &printable{w: &out}
		if _, err := w.Write([]byte(c.in)); err != nil || out.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.in, out.String(), c.want)
		}
	}
}
