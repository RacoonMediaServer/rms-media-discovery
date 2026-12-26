package rutracker

import (
	"context"

	"github.com/RacoonMediaServer/rms-media-discovery/pkg/media"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/model"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/rutrackerdb"
)

const (
	dumpSearchMinLimit = 80
	dumpSearchMaxLimit = 100
)

func dumpSearchLimit(qLimit uint) int {
	n := int(qLimit)
	if n < dumpSearchMinLimit {
		n = dumpSearchMinLimit
	}
	if n > dumpSearchMaxLimit {
		n = dumpSearchMaxLimit
	}
	return n
}

func dumpCategories(t media.ContentType) []string {
	switch t {
	case media.Movies:
		return []string{rutrackerdb.CategoryMovies, rutrackerdb.CategorySeries}
	case media.Music:
		return []string{rutrackerdb.CategoryMusic}
	default:
		return nil
	}
}

func (r *ruTrackerProvider) searchDump(q model.SearchQuery) ([]model.Torrent, error) {
	recs, err := r.dump.Search(rutrackerdb.SearchQuery{
		Query:      q.Query,
		Limit:      dumpSearchLimit(q.Limit),
		Categories: dumpCategories(q.Type),
	})
	if err != nil {
		return nil, err
	}

	out := make([]model.Torrent, 0, len(recs))
	for _, rec := range recs {
		t := torrentFromRecord(rec)
		if t.IsValid() {
			out = append(out, t)
		}
	}
	return out, nil
}

func torrentFromRecord(rec rutrackerdb.Record) model.Torrent {
	magnet := rec.Magnet()
	link := magnet
	if link == "" {
		link = rec.DetailURL()
	}
	return model.Torrent{
		Title:          rec.Title,
		Link:           link,
		SizeMB:         rec.SizeMB(),
		Seeders:        0,
		SeedersUnknown: true,
		DetailLink:     rec.DetailURL(),
		Downloader: func(ctx context.Context) ([]byte, error) {
			return []byte(magnet), nil
		},
	}
}
