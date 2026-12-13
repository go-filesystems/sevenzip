package sevenzip

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bodgit/sevenzip"
)

// memFile is an in-memory io.WriteSeeker, so a test needs no disk.
type memFile struct {
	b   []byte
	pos int64
}

func (m *memFile) Write(p []byte) (int, error) {
	if end := m.pos + int64(len(p)); end > int64(len(m.b)) {
		m.b = append(m.b, make([]byte, end-int64(len(m.b)))...)
	}
	copy(m.b[m.pos:], p)
	m.pos += int64(len(p))
	return len(p), nil
}

func (m *memFile) Seek(off int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		m.pos = off
	case io.SeekCurrent:
		m.pos += off
	case io.SeekEnd:
		m.pos = int64(len(m.b)) + off
	}
	return m.pos, nil
}

// readBack opens archive bytes with the independent Go reader.
func readBack(t *testing.T, b []byte) *sevenzip.Reader {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.7z")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := sevenzip.OpenReader(p)
	if err != nil {
		t.Fatalf("the Go reader refused the archive: %v", err)
	}
	t.Cleanup(func() { r.Close() })
	return &r.Reader
}

func TestASymlinkReadsBackAsASymlinkWithItsTarget(t *testing.T) {
	m := &memFile{}
	z, err := NewWriter(m)
	if err != nil {
		t.Fatal(err)
	}
	w, err := z.Create("real.txt")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(w, "data")
	if err := z.AddSymlink("link", "real.txt"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, f := range readBack(t, m.b).File {
		mode := f.FileInfo().Mode()
		switch f.Name {
		case "link":
			found = true
			if mode&fs.ModeSymlink == 0 {
				t.Errorf("link has mode %v, want a symlink", mode)
			}
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(rc)
			rc.Close()
			if string(got) != "real.txt" {
				t.Errorf("link target = %q", got)
			}
		case "real.txt":
			if mode&fs.ModeSymlink != 0 {
				t.Errorf("a regular file reads back as a symlink: %v", mode)
			}
		}
	}
	if !found {
		t.Fatal("link missing from the archive")
	}
}

func TestASymlinkWithNoTargetIsRefused(t *testing.T) {
	z, err := NewWriter(&memFile{})
	if err != nil {
		t.Fatal(err)
	}
	if err := z.AddSymlink("link", ""); err == nil {
		t.Fatal("an empty target was accepted")
	}
}

func TestModTimeIsRecordedForEveryEntry(t *testing.T) {
	want := time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)
	m := &memFile{}
	z, _ := NewWriter(m)
	z.ModTime = want
	w, _ := z.Create("a.txt")
	io.WriteString(w, "a")
	if err := z.AddDir("d", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := z.AddSymlink("l", "a.txt"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	files := readBack(t, m.b).File
	if len(files) != 3 {
		t.Fatalf("%d entries, want 3", len(files))
	}
	for _, f := range files {
		if !f.Modified.Equal(want) {
			t.Errorf("%s: Modified = %v, want %v", f.Name, f.Modified, want)
		}
	}
}

func TestMixedModTimeUsesTheDefinedVector(t *testing.T) {
	want := time.Date(2001, 2, 3, 4, 5, 6, 700_000_000, time.UTC)
	m := &memFile{}
	z, _ := NewWriter(m)
	w, _ := z.Create("first")
	io.WriteString(w, "1")
	z.ModTime = want
	w, _ = z.Create("second")
	io.WriteString(w, "2")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, f := range readBack(t, m.b).File {
		switch f.Name {
		case "first":
			if !f.Modified.IsZero() && f.Modified.Year() > 1700 {
				t.Errorf("first has a time it was never given: %v", f.Modified)
			}
		case "second":
			if !f.Modified.Equal(want) {
				t.Errorf("second: %v, want %v", f.Modified, want)
			}
		}
	}
}

func TestNoModTimeKeepsTheOutputDeterministic(t *testing.T) {
	build := func() []byte {
		m := &memFile{}
		z, _ := NewWriter(m)
		w, _ := z.Create("a")
		io.WriteString(w, "a")
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return m.b
	}
	if !bytes.Equal(build(), build()) {
		t.Fatal("two identical builds differ")
	}
}

func TestAModTimeOutsideFiletimeIsRefused(t *testing.T) {
	for _, bad := range []time.Time{
		time.Date(1500, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(40000, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		z, _ := NewWriter(&memFile{})
		z.ModTime = bad
		if _, err := z.Create("a"); err == nil {
			t.Errorf("Create accepted %v", bad)
		}
		if err := z.AddDir("d", 0o755); err == nil {
			t.Errorf("AddDir accepted %v", bad)
		}
	}
}

func TestFiletimeBoundaries(t *testing.T) {
	if v, err := toFiletime(time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil || v != 0 {
		t.Errorf("1601 epoch = %d, %v", v, err)
	}
	if v, err := toFiletime(time.Unix(0, 0)); err != nil || v != 116444736000000000 {
		t.Errorf("unix epoch = %d, %v", v, err)
	}
}

// With no time defined for any entry the property must not be written at all:
// an all-undefined vector would be a valid header that says nothing, and would
// make every default archive longer.
func TestNoTimesWritesNoMTimeProperty(t *testing.T) {
	z, _ := NewWriter(&memFile{})
	w, _ := z.Create("a")
	io.WriteString(w, "a")
	if err := z.AddDir("d", 0o755); err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	z.writeMTimes(&b)
	if b.Len() != 0 {
		t.Fatalf("wrote %d bytes of kMTime with no time defined: % x", b.Len(), b.Bytes())
	}
	z.files[0].mtime = 1
	z.writeMTimes(&b)
	if b.Len() == 0 || b.Bytes()[0] != idMTime {
		t.Fatalf("a defined time wrote %x", b.Bytes())
	}
}

// A link whose entry cannot be created (here: a ModTime no FILETIME holds, and
// an empty name) must report it and leave no half-recorded entry behind.
func TestASymlinkThatCannotBeCreatedReportsIt(t *testing.T) {
	z, _ := NewWriter(&memFile{})
	z.ModTime = time.Date(40000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := z.AddSymlink("l", "t"); err == nil {
		t.Error("a link with an unrepresentable ModTime was accepted")
	}
	z.ModTime = time.Time{}
	if err := z.AddSymlink("", "t"); err == nil {
		t.Error("a link with no name was accepted")
	}
	if z.cur != nil {
		t.Error("a refused link left an open entry")
	}
}
