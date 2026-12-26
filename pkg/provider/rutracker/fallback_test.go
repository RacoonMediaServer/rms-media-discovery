package rutracker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/RacoonMediaServer/rms-media-discovery/pkg/media"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/model"
	"github.com/RacoonMediaServer/rms-media-discovery/pkg/rutrackerdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const jojoTitle = "Невероятные приключения ДжоДжо / JoJo Stardust Crusaders [2014, BDRemux] [1080p]"

func sampleDump(t *testing.T) string {
	t.Helper()
	src, err := os.Open("../../rutrackerdb/testdata/sample.xml")
	require.NoError(t, err)
	defer src.Close()

	dbPath := filepath.Join(t.TempDir(), "rutracker.db")
	db, err := rutrackerdb.Create(dbPath)
	require.NoError(t, err)
	_, _, err = db.Import(src, rutrackerdb.ImportOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return dbPath
}

func providerWithDump(t *testing.T, access model.AccessProvider, dbPath string) providerCloser {
	t.Helper()
	p := NewProviderWithIndex(access, nil, dbPath)
	t.Cleanup(func() {
		if c, ok := p.(interface{ Close() error }); ok {
			_ = c.Close()
		}
	})
	return p
}

type providerCloser interface {
	SearchTorrents(ctx context.Context, q model.SearchQuery) ([]model.Torrent, error)
}

func TestFallback_LiveSuccessIgnoresDump(t *testing.T) {
	fakeSite(t)
	dbPath := sampleDump(t)
	access := &fakeAccess{accounts: []model.Credentials{{AccountId: "rutracker.1", Cookies: goodCookies, UserAgent: goodUA}}}
	p := providerWithDump(t, access, dbPath)

	// Fake site always returns "Матрица"; dump would return JoJo for this query.
	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, "Матрица", result[0].Title)
	assert.False(t, result[0].SeedersUnknown)

	data, err := result[0].Downloader(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "d8:announce", string(data))
}

func TestFallback_EmptyLiveStaysEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cf, err := r.Cookie("cf_clearance")
		if err != nil || cf.Value != "cf" || r.UserAgent() != goodUA {
			w.Header().Set("cf-mitigated", "challenge")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`<html><body><span id="logged-in-username">user</span>
<table id="tor-tbl"><tbody></tbody></table></body></html>`))
	}))
	prev := baseURL
	baseURL = srv.URL
	t.Cleanup(func() {
		baseURL = prev
		srv.Close()
	})

	dbPath := sampleDump(t)
	access := &fakeAccess{accounts: []model.Credentials{{AccountId: "rutracker.1", Cookies: goodCookies, UserAgent: goodUA}}}
	p := providerWithDump(t, access, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestFallback_NoAccountUsesDump(t *testing.T) {
	dbPath := sampleDump(t)
	p := providerWithDump(t, &fakeAccess{}, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, jojoTitle, result[0].Title)
	assert.True(t, result[0].SeedersUnknown)
	assert.Equal(t, uint(0), result[0].Seeders)
	assert.NotEmpty(t, result[0].DetailLink)
	assert.Contains(t, result[0].DetailLink, "viewtopic.php?t=5873270")
	assert.Greater(t, result[0].SizeMB, uint64(0))

	data, err := result[0].Downloader(context.Background())
	require.NoError(t, err)
	assert.Contains(t, string(data), "magnet:?xt=urn:btih:")
	assert.Contains(t, string(data), "90db909fba522d18db6fc631b3e7b5fdebacd94b")
}

func TestFallback_ChallengeUsesDump(t *testing.T) {
	fakeSite(t)
	dbPath := sampleDump(t)
	access := &fakeAccess{accounts: []model.Credentials{{AccountId: "rutracker.1", Cookies: goodCookies, UserAgent: "another-UA"}}}
	p := providerWithDump(t, access, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, jojoTitle, result[0].Title)
}

func TestFallback_ExpiredSessionUsesDump(t *testing.T) {
	fakeSite(t)
	dbPath := sampleDump(t)
	access := &fakeAccess{accounts: []model.Credentials{{AccountId: "rutracker.1", Cookies: "bb_session=old; cf_clearance=cf", UserAgent: goodUA}}}
	p := providerWithDump(t, access, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, jojoTitle, result[0].Title)
}

func TestFallback_NetworkErrorUsesDump(t *testing.T) {
	prev := baseURL
	baseURL = "http://127.0.0.1:1"
	t.Cleanup(func() { baseURL = prev })

	dbPath := sampleDump(t)
	access := &fakeAccess{accounts: []model.Credentials{{AccountId: "rutracker.1", Cookies: goodCookies, UserAgent: goodUA}}}
	p := providerWithDump(t, access, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, jojoTitle, result[0].Title)
}

func TestFallback_NoDumpKeepsLiveError(t *testing.T) {
	p := NewProvider(&fakeAccess{}, nil)
	_, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	assert.Error(t, err)
}

func TestFallback_MissingDumpKeepsLiveError(t *testing.T) {
	p := NewProviderWithIndex(&fakeAccess{}, nil, filepath.Join(t.TempDir(), "missing.db"))
	_, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо"})
	assert.Error(t, err)
}

func TestFallback_MoviesTypeFiltersDump(t *testing.T) {
	dbPath := sampleDump(t)
	p := providerWithDump(t, &fakeAccess{}, dbPath)

	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо", Type: media.Movies})
	require.NoError(t, err)
	require.Len(t, result, 1)

	result, err = p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо", Type: media.Music})
	require.NoError(t, err)
	assert.Empty(t, result)
}

func TestFallback_SearchHintsStillApplied(t *testing.T) {
	dbPath := sampleDump(t)
	p := providerWithDump(t, &fakeAccess{}, dbPath)

	year := uint(2014)
	result, err := p.SearchTorrents(context.Background(), model.SearchQuery{Query: "ДжоДжо", Type: media.Movies, Year: &year})
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, jojoTitle, result[0].Title)
}
