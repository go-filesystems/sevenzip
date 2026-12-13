package sevenzip

import (
	"bytes"
	"testing"
)

// FuzzNumber feeds readNumber arbitrary bytes, which must never panic nor read
// past the input, and round-trips every value it accepts through writeNumber.
func FuzzNumber(f *testing.F) {
	f.Add([]byte{0x00})
	f.Add([]byte{0x7f})
	f.Add([]byte{0x80, 0x80})
	f.Add([]byte{0xff, 1, 2, 3, 4, 5, 6, 7, 8})
	f.Add([]byte{0xff})
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bytes.NewReader(in)
		v, err := readNumber(r)
		if err != nil {
			return
		}
		var out bytes.Buffer
		if err := writeNumber(&out, v); err != nil {
			t.Fatal(err)
		}
		back, err := readNumber(bytes.NewReader(out.Bytes()))
		if err != nil || back != v {
			t.Fatalf("%d re-read as %d (%v)", v, back, err)
		}
	})
}
