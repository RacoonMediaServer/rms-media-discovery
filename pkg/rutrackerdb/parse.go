package rutrackerdb

import (
	"bufio"
	"bytes"
	"fmt"
	"html"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/ulikunitz/xz"
)

const (
	maxRecordSize = 32 << 20
	readChunk     = 64 << 10
)

// ParseOptions controls how much of each dump record is kept.
type ParseOptions struct {
	WithContent bool
	WithFiles   bool
}

// OpenDump opens a plain XML dump or an .xz-compressed dump for streaming.
func OpenDump(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}

	header := make([]byte, 6)
	n, err := io.ReadFull(f, header)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		f.Close()
		return nil, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}

	if n >= 6 && bytes.Equal(header, []byte{0xFD, '7', 'z', 'X', 'Z', 0x00}) {
		// Official dumps are packed with a 1 GiB LZMA2 dictionary; the library default is 128 MiB.
		xr, err := (xz.ReaderConfig{DictCap: 1 << 30}).NewReader(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("xz: %w", err)
		}
		return &xzDump{file: f, reader: xr}, nil
	}
	return f, nil
}

type xzDump struct {
	file   *os.File
	reader *xz.Reader
}

func (d *xzDump) Read(p []byte) (int, error) { return d.reader.Read(p) }
func (d *xzDump) Close() error               { return d.file.Close() }

// Scanner streams torrent records from a dump without loading the whole XML.
type Scanner struct {
	r   *bufio.Reader
	buf []byte
	opt ParseOptions
	err error
}

func NewScanner(r io.Reader, opt ParseOptions) *Scanner {
	return &Scanner{r: bufio.NewReaderSize(r, readChunk), opt: opt}
}

// Next returns the next parsed record. io.EOF means the dump is finished.
func (s *Scanner) Next() (Record, error) {
	if s.err != nil {
		return Record{}, s.err
	}
	for {
		raw, ok, err := s.nextRaw()
		if err != nil {
			s.err = err
			return Record{}, err
		}
		if !ok {
			s.err = io.EOF
			return Record{}, io.EOF
		}
		rec, err := ParseRecord(raw, s.opt)
		if err != nil {
			// skip broken records, keep scanning
			continue
		}
		return rec, nil
	}
}

func (s *Scanner) nextRaw() ([]byte, bool, error) {
	for {
		start := bytes.Index(s.buf, []byte("<torrent id="))
		if start < 0 {
			if err := s.fill(); err != nil {
				if err == io.EOF {
					return nil, false, nil
				}
				return nil, false, err
			}
			if len(s.buf) > maxRecordSize {
				// keep a tail so a split start tag is not lost
				s.buf = append([]byte(nil), s.buf[len(s.buf)-32:]...)
			}
			continue
		}
		if start > 0 {
			s.buf = s.buf[start:]
		}

		end, ok := findRecordEnd(s.buf)
		if !ok {
			if len(s.buf) > maxRecordSize {
				return nil, false, fmt.Errorf("torrent record exceeds %d bytes", maxRecordSize)
			}
			if err := s.fill(); err != nil {
				if err == io.EOF {
					return nil, false, nil
				}
				return nil, false, err
			}
			continue
		}

		raw := append([]byte(nil), s.buf[:end]...)
		s.buf = s.buf[end:]
		return raw, true, nil
	}
}

func (s *Scanner) fill() error {
	tmp := make([]byte, readChunk)
	n, err := s.r.Read(tmp)
	if n > 0 {
		s.buf = append(s.buf, tmp[:n]...)
	}
	if err == io.EOF {
		if n == 0 {
			return io.EOF
		}
		return nil
	}
	return err
}

// findRecordEnd returns the index just after </torrent>, skipping CDATA sections.
func findRecordEnd(buf []byte) (int, bool) {
	i := 0
	for i < len(buf) {
		if bytes.HasPrefix(buf[i:], []byte("<![CDATA[")) {
			j := bytes.Index(buf[i+9:], []byte("]]>"))
			if j < 0 {
				return 0, false
			}
			i += 9 + j + 3
			continue
		}
		if bytes.HasPrefix(buf[i:], []byte("</torrent>")) {
			return i + len("</torrent>"), true
		}
		i++
	}
	return 0, false
}

// ParseRecord converts one <torrent>...</torrent> block into a Record.
func ParseRecord(raw []byte, opt ParseOptions) (Record, error) {
	s := string(raw)
	openEnd := strings.IndexByte(s, '>')
	if openEnd < 0 {
		return Record{}, fmt.Errorf("truncated torrent tag")
	}
	open := s[:openEnd+1]

	id, err := parseUintAttr(open, "id")
	if err != nil {
		return Record{}, err
	}
	size, _ := parseUintAttr(open, "size")
	unixTS, _ := parseIntAttr(open, "unixts")

	rec := Record{
		TopicID:    id,
		Registered: unixTS,
		Size:       size,
		Title:      innerText(s, "title"),
	}

	if tag, ok := findSelfClosing(s, "torrent"); ok {
		rec.InfoHash = strings.ToUpper(attr(tag, "hash"))
		rec.TrackerID, _ = strconv.Atoi(attr(tag, "tracker_id"))
	}
	if rec.Title == "" || rec.InfoHash == "" {
		return Record{}, fmt.Errorf("torrent %d: missing title or hash", rec.TopicID)
	}

	if tag, _, ok := findPaired(s, "forum"); ok {
		rec.ForumID, _ = strconv.Atoi(attr(tag, "id"))
		rec.ForumName = innerText(s, "forum")
	}

	if tag, ok := findOpen(s, "del"); ok {
		rec.Deleted = true
		if dead := attr(tag, "dead"); dead != "" {
			v := dead == "true" || dead == "1"
			rec.Dead = &v
		}
	}

	if opt.WithContent {
		rec.Content = innerRaw(s, "content")
	}
	if opt.WithFiles {
		rec.Files = parseFiles(s)
	}
	rec.Old = parseOld(s)
	return rec, nil
}

func parseFiles(s string) []File {
	// file/dir tags live after </content> (or after </forum> if content is missing)
	rest := s
	if i := strings.LastIndex(s, "</content>"); i >= 0 {
		rest = s[i+len("</content>"):]
	} else if i := strings.LastIndex(s, "</forum>"); i >= 0 {
		rest = s[i+len("</forum>"):]
	}

	var files []File
	var stack []string
	for len(rest) > 0 {
		lt := strings.IndexByte(rest, '<')
		if lt < 0 {
			break
		}
		rest = rest[lt:]
		gt := strings.IndexByte(rest, '>')
		if gt < 0 {
			break
		}
		tag := rest[:gt+1]
		rest = rest[gt+1:]

		switch {
		case strings.HasPrefix(tag, "<dir "):
			stack = append(stack, unescape(attr(tag, "name")))
		case tag == "</dir>":
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case strings.HasPrefix(tag, "<file "):
			name := unescape(attr(tag, "name"))
			size, _ := strconv.ParseUint(attr(tag, "size"), 10, 64)
			path := name
			if len(stack) > 0 {
				path = strings.Join(stack, "/") + "/" + name
			}
			files = append(files, File{Path: path, Size: size})
		}
	}
	return files
}

func parseOld(s string) []OldVersion {
	var out []OldVersion
	rest := s
	for {
		i := strings.Index(rest, "<old ")
		if i < 0 {
			return out
		}
		rest = rest[i:]
		gt := strings.IndexByte(rest, '>')
		if gt < 0 {
			return out
		}
		tag := rest[:gt+1]
		rest = rest[gt+1:]
		end := strings.Index(rest, "</old>")
		if end < 0 {
			return out
		}
		unixTS, _ := strconv.ParseInt(attr(tag, "unixts"), 10, 64)
		out = append(out, OldVersion{
			Hash:   strings.ToUpper(attr(tag, "hash")),
			Time:   attr(tag, "time"),
			UnixTS: unixTS,
			Title:  unescape(strings.TrimSpace(rest[:end])),
		})
		rest = rest[end+len("</old>"):]
	}
}

func innerText(s, tag string) string {
	return unescape(strings.TrimSpace(innerRaw(s, tag)))
}

func innerRaw(s, tag string) string {
	_, body, ok := findPaired(s, tag)
	if !ok {
		return ""
	}
	body = strings.TrimSpace(body)
	if strings.HasPrefix(body, "<![CDATA[") && strings.HasSuffix(body, "]]>") {
		return body[len("<![CDATA[") : len(body)-len("]]>")]
	}
	return body
}

func findPaired(s, tag string) (open, body string, ok bool) {
	start := indexTag(s, tag)
	if start < 0 {
		return "", "", false
	}
	gt := strings.IndexByte(s[start:], '>')
	if gt < 0 {
		return "", "", false
	}
	open = s[start : start+gt+1]
	if strings.HasSuffix(strings.TrimSpace(open), "/>") {
		return open, "", true
	}
	close := "</" + tag + ">"
	from := start + gt + 1
	end := strings.Index(s[from:], close)
	if end < 0 {
		return "", "", false
	}
	return open, s[from : from+end], true
}

func findSelfClosing(s, tag string) (string, bool) {
	// the dump uses <torrent hash="..." tracker_id="..."/> inside <torrent id="...">
	needle := "<" + tag + " "
	from := 0
	for {
		i := strings.Index(s[from:], needle)
		if i < 0 {
			return "", false
		}
		i += from
		// skip the outer <torrent id=...>
		if tag == "torrent" && strings.HasPrefix(s[i:], "<torrent id=") {
			from = i + len(needle)
			continue
		}
		gt := strings.IndexByte(s[i:], '>')
		if gt < 0 {
			return "", false
		}
		return s[i : i+gt+1], true
	}
}

func findOpen(s, tag string) (string, bool) {
	i := indexTag(s, tag)
	if i < 0 {
		return "", false
	}
	gt := strings.IndexByte(s[i:], '>')
	if gt < 0 {
		return "", false
	}
	return s[i : i+gt+1], true
}

func indexTag(s, tag string) int {
	// match <tag ...> or <tag>
	a := strings.Index(s, "<"+tag+" ")
	b := strings.Index(s, "<"+tag+">")
	c := strings.Index(s, "<"+tag+"/>")
	best := -1
	for _, i := range []int{a, b, c} {
		if i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

func parseUintAttr(tag, name string) (uint64, error) {
	v := attr(tag, name)
	if v == "" {
		return 0, fmt.Errorf("missing attribute %s", name)
	}
	return strconv.ParseUint(v, 10, 64)
}

func parseIntAttr(tag, name string) (int64, error) {
	v := attr(tag, name)
	if v == "" {
		return 0, fmt.Errorf("missing attribute %s", name)
	}
	return strconv.ParseInt(v, 10, 64)
}

func attr(tag, name string) string {
	key := name + `="`
	i := strings.Index(tag, key)
	if i < 0 {
		return ""
	}
	rest := tag[i+len(key):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return ""
	}
	return rest[:j]
}

func unescape(s string) string {
	return html.UnescapeString(s)
}
