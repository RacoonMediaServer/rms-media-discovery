package rutrackerdb

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImportSearchGet(t *testing.T) {
	src, err := os.Open("testdata/sample.xml")
	require.NoError(t, err)
	defer src.Close()

	dbPath := filepath.Join(t.TempDir(), "rutracker.db")
	db, err := Create(dbPath)
	require.NoError(t, err)

	imported, skipped, err := db.Import(src, ImportOptions{
		ParseOptions: ParseOptions{WithFiles: true, WithContent: true},
		BatchSize:    2,
	})
	require.NoError(t, err)
	require.Equal(t, 4, imported)
	require.Equal(t, 2, skipped)
	require.NoError(t, db.Close())

	ro, err := Open(dbPath)
	require.NoError(t, err)
	defer ro.Close()

	n, err := ro.Count()
	require.NoError(t, err)
	require.Equal(t, 4, n)

	found, err := ro.Search(SearchQuery{Query: "Матрица", Limit: 10})
	require.NoError(t, err)
	require.Empty(t, found, "deleted matrix must be skipped by default")

	found, err = ro.Search(SearchQuery{Query: "ДжоДжо", Limit: 10})
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, uint64(5873270), found[0].TopicID)
	require.Contains(t, found[0].Magnet(), "urn:btih:90db909fba522d18db6fc631b3e7b5fdebacd94b")

	found, err = ro.Search(SearchQuery{Query: "OMD", Limit: 10})
	require.NoError(t, err)
	require.Len(t, found, 1)

	found, err = ro.Search(SearchQuery{Query: "Best Seventies", ForumID: 2261, Limit: 10})
	require.NoError(t, err)
	require.Len(t, found, 1)

	rec, err := ro.Get(904716)
	require.NoError(t, err)
	require.Equal(t, "The Best of the Seventies disc 2 - видеоколлекция хитов 70-х годов диск 2 [2008, Rock, Pop, DVD5]", rec.Title)
	require.Len(t, rec.Files, 3)
	require.Equal(t, "BestOf70vol2/VIDEO_TS/VTS_01_1.VOB", rec.Files[2].Path)
	require.Equal(t, "https://rutracker.org/forum/viewtopic.php?t=904716", rec.DetailURL())

	byHash, err := ro.GetByHash("5bfbeb7c5643b9e54a66179463a1ef05b2567720")
	require.NoError(t, err)
	require.Equal(t, uint64(4435982), byHash.TopicID)
	require.Contains(t, byHash.Content, "Live & Acoustic")
}

func TestSearchCategories(t *testing.T) {
	src, err := os.Open("testdata/sample.xml")
	require.NoError(t, err)
	defer src.Close()

	dbPath := filepath.Join(t.TempDir(), "cats.db")
	db, err := Create(dbPath)
	require.NoError(t, err)
	_, _, err = db.Import(src, ImportOptions{})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	ro, err := Open(dbPath)
	require.NoError(t, err)
	defer ro.Close()
	require.NoError(t, ro.Ping())

	found, err := ro.Search(SearchQuery{Query: "ДжоДжо", Limit: 10, Categories: []string{CategoryMovies, CategorySeries}})
	require.NoError(t, err)
	require.Len(t, found, 1)
	require.Equal(t, uint64(5873270), found[0].TopicID)

	found, err = ro.Search(SearchQuery{Query: "ДжоДжо", Limit: 10, Categories: []string{CategoryMusic}})
	require.NoError(t, err)
	require.Empty(t, found)

	found, err = ro.Search(SearchQuery{Query: "OMD", Limit: 10})
	require.NoError(t, err)
	require.Len(t, found, 1)

	// "Музыкальное видео" must not match the music category prefix "Музыка".
	found, err = ro.Search(SearchQuery{Query: "OMD", Limit: 10, Categories: []string{CategoryMusic}})
	require.NoError(t, err)
	require.Empty(t, found)
}

func TestImportKeepCategories(t *testing.T) {
	src, err := os.Open("testdata/sample.xml")
	require.NoError(t, err)
	defer src.Close()

	dbPath := filepath.Join(t.TempDir(), "keep.db")
	db, err := Create(dbPath)
	require.NoError(t, err)
	defer db.Close()

	imported, skipped, err := db.Import(src, ImportOptions{
		KeepCategories: []string{CategoryMovies, CategorySeries},
	})
	require.NoError(t, err)
	require.Equal(t, 1, imported) // only live JoJo from cinema/anime forum; Oppenheimer is deleted
	require.Equal(t, 5, skipped)

	n, err := db.Count()
	require.NoError(t, err)
	require.Equal(t, 1, n)
}

func TestImportKeepMusicSkipsClips(t *testing.T) {
	src, err := os.Open("testdata/sample.xml")
	require.NoError(t, err)
	defer src.Close()

	dbPath := filepath.Join(t.TempDir(), "music.db")
	db, err := Create(dbPath)
	require.NoError(t, err)
	defer db.Close()

	imported, skipped, err := db.Import(src, ImportOptions{
		KeepCategories: []string{CategoryMusic},
	})
	require.NoError(t, err)
	require.Equal(t, 0, imported)
	require.Equal(t, 6, skipped)
}
