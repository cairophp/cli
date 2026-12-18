package main

import (
	"fmt"
	"io"
	"os"
	"unicode/utf8"
)

// terminalSafe is w, or for a terminal a writer that writes as text what a
// terminal would act on (escape sequences, a carriage return, other control
// characters, bytes that are no UTF-8), with new lines and tabs as they are:
// a server's log can carry what its clients sent. cairophp/cairo's
// admin.Printable from v0.19.
func terminalSafe(w io.Writer) io.Writer {
	f, ok := w.(*os.File)
	if !ok {
		return w
	}
	if info, err := f.Stat(); err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return w
	}
	return &printable{w: w}
}

type printable struct {
	w    io.Writer
	rest []byte // the start of a character that the next write ends
}

func (p *printable) Write(b []byte) (int, error) {
	n := len(b)
	if len(p.rest) > 0 {
		b = append(p.rest, b...)
		p.rest = nil
	}
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		switch {
		case r == utf8.RuneError && size <= 1 && !utf8.FullRune(b):
			p.rest = append([]byte(nil), b...)
			b = nil
			continue
		case r == utf8.RuneError && size <= 1:
			out = fmt.Appendf(out, `\x%02x`, b[0])
		case r == '\n' || r == '\t':
			out = append(out, b[0])
		case r < 0x20 || r == 0x7f:
			out = fmt.Appendf(out, `\x%02x`, r)
		case r >= 0x80 && r <= 0x9f:
			out = fmt.Appendf(out, `\u%04x`, r)
		default:
			out = append(out, b[:size]...)
		}
		b = b[size:]
	}
	if _, err := p.w.Write(out); err != nil {
		return 0, err
	}
	return n, nil
}
