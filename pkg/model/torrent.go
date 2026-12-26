package model

import (
	"context"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/heuristic"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/media"
)

// DownloadFunc is a function which can download the torrent
type DownloadFunc func(ctx context.Context) ([]byte, error)

// Torrent is an internal representation of torrent record
type Torrent struct {
	Title   string
	Link    string
	SizeMB  uint64
	Seeders uint
	// SeedersUnknown is set when the source has no seeder data (dump fallback).
	// Ranking must not treat Seeders == 0 as a dead torrent in that case.
	SeedersUnknown bool
	Info           heuristic.Info

	DetailLink string
	Downloader DownloadFunc
}

func (t Torrent) IsValid() bool {
	return t.Link != "" && t.Title != ""
}

type SearchQuery struct {
	Query       string
	Type        media.ContentType
	Limit       uint
	Year        *uint
	Season      *uint
	Strong      bool
	Discography bool
}
