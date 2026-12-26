package torrents

import (
	"testing"

	"github.com/RacoonMediaServer/rms-media-discovery/pkg/heuristic"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/media"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRankKeepsUnknownSeeders(t *testing.T) {
	torrents := []model.Torrent{
		{
			Title:          "Dump Matrix BDRip",
			Link:           "magnet:?xt=urn:btih:aaa",
			Seeders:        0,
			SeedersUnknown: true,
			Info:           heuristic.Info{Titles: []string{"matrix"}, Type: media.Movies},
		},
		{
			Title:   "Live dead torrent",
			Link:    "dl.php?t=1",
			Seeders: 0,
			Info:    heuristic.Info{Titles: []string{"matrix"}, Type: media.Movies},
		},
		{
			Title:   "Live seeded torrent",
			Link:    "dl.php?t=2",
			Seeders: 12,
			Info:    heuristic.Info{Titles: []string{"matrix"}, Type: media.Movies},
		},
	}

	got := rank(torrents, model.SearchQuery{Query: "matrix", Type: media.Movies, Limit: 10, Strong: true})
	require.Len(t, got, 2)
	titles := []string{got[0].Title, got[1].Title}
	assert.Contains(t, titles, "Dump Matrix BDRip")
	assert.Contains(t, titles, "Live seeded torrent")
	assert.NotContains(t, titles, "Live dead torrent")
}
