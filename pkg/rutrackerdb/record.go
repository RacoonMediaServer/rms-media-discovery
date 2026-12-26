package rutrackerdb

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const detailURLPrefix = "https://rutracker.org/forum/viewtopic.php?t="

// File is a single file inside a torrent, with path relative to the torrent root.
type File struct {
	Path string `json:"path"`
	Size uint64 `json:"size"`
}

// OldVersion is a previous infohash of the same topic.
type OldVersion struct {
	Hash   string `json:"hash"`
	Time   string `json:"time,omitempty"`
	UnixTS int64  `json:"unixts,omitempty"`
	Title  string `json:"title,omitempty"`
}

// Record is the stored representation of one dump torrent.
// It contains every field the live RuTracker provider needs for search
// (title, size, topic id) plus infohash/tracker so a magnet can be built
// without contacting the site. Seeders are absent from the dump.
type Record struct {
	TopicID    uint64
	Registered int64 // unix timestamp
	Size       uint64
	Title      string
	InfoHash   string
	TrackerID  int
	ForumID    int
	ForumName  string
	Deleted    bool
	Dead       *bool // filled only when <del dead="..."/> is present
	Content    string
	Files      []File
	Old        []OldVersion
}

// SizeMB converts the dump size in bytes to megabytes, matching model.Torrent.SizeMB.
func (r Record) SizeMB() uint64 {
	return r.Size / (1024 * 1024)
}

// DetailURL is the topic page, analogous to the provider DetailLink.
func (r Record) DetailURL() string {
	return detailURLPrefix + strconv.FormatUint(r.TopicID, 10)
}

// TrackerURL maps dump tracker_id to the announce URL described in the dump format.
// Tracker 0 is used for deleted torrents and has no announce URL.
func TrackerURL(trackerID int) string {
	switch trackerID {
	case 0:
		return ""
	case 1:
		return "http://bt.t-ru.org/ann?magnet"
	default:
		return fmt.Sprintf("http://bt%d.t-ru.org/ann?magnet", trackerID)
	}
}

// Magnet builds a magnet URI from infohash, title, size and tracker.
// A .torrent file cannot be reconstructed: the dump has no piece hashes.
func (r Record) Magnet() string {
	if r.InfoHash == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("magnet:?xt=urn:btih:")
	b.WriteString(strings.ToLower(r.InfoHash))
	if r.Title != "" {
		b.WriteString("&dn=")
		b.WriteString(url.QueryEscape(r.Title))
	}
	if tr := TrackerURL(r.TrackerID); tr != "" {
		b.WriteString("&tr=")
		b.WriteString(url.QueryEscape(tr))
	}
	if r.Size > 0 {
		b.WriteString("&xl=")
		b.WriteString(strconv.FormatUint(r.Size, 10))
	}
	return b.String()
}
