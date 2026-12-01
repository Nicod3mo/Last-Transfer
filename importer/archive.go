package importer

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// MiB is one mebibyte.
const MiB = 1 << 20

// Limits bound the work an untrusted feed or scenario file can cause.
type Limits struct {
	MaxArchiveBytes  int64 // size of the ZIP file itself
	MaxEntries       int   // entries in the ZIP's central directory
	MaxFileBytes     int64 // uncompressed bytes read from any one feed file
	MaxTotalBytes    int64 // uncompressed bytes read from all feed files together
	MaxRatio         int64 // uncompressed:compressed ratio allowed once a file passes 1 MiB
	MaxLineBytes     int   // longest physical line in a feed file
	MaxScenarioBytes int64 // size of the scenario JSON
}

// DefaultLimits suit the bundled demo feed and most agencies' full feeds.
// Files are streamed, so only the two selected trips are held in memory.
func DefaultLimits() Limits {
	return Limits{
		MaxArchiveBytes:  256 * MiB,
		MaxEntries:       200,
		MaxFileBytes:     512 * MiB,
		MaxTotalBytes:    1024 * MiB,
		MaxRatio:         100,
		MaxLineBytes:     64 * 1024,
		MaxScenarioBytes: 64 * 1024,
	}
}

func (l Limits) validate() error {
	if l.MaxArchiveBytes <= 0 || l.MaxEntries <= 0 || l.MaxFileBytes <= 0 || l.MaxTotalBytes <= 0 ||
		l.MaxRatio <= 0 || l.MaxLineBytes <= 0 || l.MaxScenarioBytes <= 0 {
		return errors.New("every limit must be positive")
	}
	return nil
}

// errMissingFile reports a feed file that is not in the ZIP.
type errMissingFile string

func (e errMissingFile) Error() string { return "the feed has no " + string(e) }

func isMissing(err error) bool {
	var m errMissingFile
	return errors.As(err, &m)
}

// limitError reports a feed that expands past one of the Limits.
type limitError struct{ msg string }

func (e *limitError) Error() string { return e.msg }

// archive gives bounded, streaming access to the files of a GTFS ZIP.
type archive struct {
	files  map[string]*zip.File
	limits Limits
	read   int64 // uncompressed bytes read so far, across all files
}

func openArchive(r io.ReaderAt, size int64, l Limits) (*archive, error) {
	if size > l.MaxArchiveBytes {
		return nil, &limitError{fmt.Sprintf("the feed ZIP is %d bytes; the limit is %d", size, l.MaxArchiveBytes)}
	}
	zr, err := zip.NewReader(r, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("read feed ZIP: %w", err)
	}
	if len(zr.File) > l.MaxEntries {
		return nil, &limitError{fmt.Sprintf("the feed ZIP has %d entries; the limit is %d", len(zr.File), l.MaxEntries)}
	}
	a := &archive{files: make(map[string]*zip.File), limits: l}
	wrapped := make(map[string]*zip.File)
	for _, f := range zr.File {
		name := f.Name
		if strings.HasSuffix(name, "/") || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") {
			continue
		}
		dir, base := path.Split(name)
		switch {
		case dir == "":
			a.files[base] = f
		case strings.Count(dir, "/") == 1: // a feed zipped inside one folder
			if _, seen := wrapped[base]; !seen {
				wrapped[base] = f
			}
		}
	}
	for base, f := range wrapped {
		if _, ok := a.files[base]; !ok {
			a.files[base] = f
		}
	}
	return a, nil
}

// open streams one feed file. The limits are enforced on the bytes actually
// produced, so a ZIP header that understates a file's size can't slip past.
func (a *archive) open(name string) (io.ReadCloser, error) {
	f, ok := a.files[name]
	if !ok {
		return nil, errMissingFile(name)
	}
	l := a.limits
	if f.UncompressedSize64 > uint64(l.MaxFileBytes) {
		return nil, &limitError{fmt.Sprintf("%s expands to %d bytes; the per-file limit is %d", name, f.UncompressedSize64, l.MaxFileBytes)}
	}
	if overRatio(f.UncompressedSize64, f.CompressedSize64, l.MaxRatio) {
		return nil, &limitError{fmt.Sprintf("%s expands more than %d:1; refusing a likely ZIP bomb", name, l.MaxRatio)}
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	return &boundedReader{rc: rc, a: a, name: name, compressed: f.CompressedSize64}, nil
}

type boundedReader struct {
	rc         io.ReadCloser
	a          *archive
	name       string
	compressed uint64
	n          int64 // bytes produced by this file
	line       int   // length of the current line
}

func (b *boundedReader) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	b.n += int64(n)
	b.a.read += int64(n)
	l := b.a.limits
	switch {
	case b.n > l.MaxFileBytes:
		return n, &limitError{fmt.Sprintf("%s expands beyond the per-file limit of %d bytes", b.name, l.MaxFileBytes)}
	case b.a.read > l.MaxTotalBytes:
		return n, &limitError{fmt.Sprintf("the feed expands beyond the total limit of %d bytes", l.MaxTotalBytes)}
	case overRatio(uint64(b.n), b.compressed, l.MaxRatio):
		return n, &limitError{fmt.Sprintf("%s expands more than %d:1; refusing a likely ZIP bomb", b.name, l.MaxRatio)}
	}
	for _, c := range p[:n] {
		if c == '\n' {
			b.line = 0
			continue
		}
		if b.line++; b.line > l.MaxLineBytes {
			return n, &limitError{fmt.Sprintf("%s has a line longer than %d bytes", b.name, l.MaxLineBytes)}
		}
	}
	return n, err
}

func (b *boundedReader) Close() error { return b.rc.Close() }

func overRatio(uncompressed, compressed uint64, max int64) bool {
	if uncompressed <= MiB {
		return false
	}
	return compressed == 0 || uncompressed/compressed > uint64(max)
}

// row is one CSV record, read by column name.
type row struct {
	file string
	line int
	cols map[string]int
	rec  []string
}

func (r row) get(col string) string {
	i, ok := r.cols[col]
	if !ok || i >= len(r.rec) {
		return ""
	}
	return strings.TrimSpace(r.rec[i])
}

func (r row) errorf(format string, args ...any) error {
	return fmt.Errorf("%s line %d: %s", r.file, r.line, fmt.Sprintf(format, args...))
}

// eachRow streams the rows of one feed file to fn. The header must name every
// required column; columns may come in any order and extra ones are ignored.
func (a *archive) eachRow(name string, required []string, fn func(row) error) error {
	rc, err := a.open(name)
	if err != nil {
		return err
	}
	defer rc.Close()
	br := bufio.NewReader(rc)
	if bom, _ := br.Peek(3); bytes.Equal(bom, []byte("\xef\xbb\xbf")) {
		if _, err := br.Discard(3); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	cr.LazyQuotes = true
	header, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return fmt.Errorf("%s is empty", name)
	}
	if err != nil {
		return readError(name, err)
	}
	cols := make(map[string]int, len(header))
	for i, h := range header {
		if h = strings.TrimSpace(h); h != "" {
			if _, dup := cols[h]; !dup {
				cols[h] = i
			}
		}
	}
	for _, c := range required {
		if _, ok := cols[c]; !ok {
			return fmt.Errorf("%s has no %s column", name, c)
		}
	}
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return readError(name, err)
		}
		line, _ := cr.FieldPos(0)
		if err := fn(row{file: name, line: line, cols: cols, rec: rec}); err != nil {
			return err
		}
	}
}

func readError(name string, err error) error {
	var le *limitError
	if errors.As(err, &le) {
		return le
	}
	return fmt.Errorf("%s: %w", name, err)
}
