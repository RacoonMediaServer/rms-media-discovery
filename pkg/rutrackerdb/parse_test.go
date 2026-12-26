package rutrackerdb

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/ulikunitz/xz"
)

func TestParseSampleRecords(t *testing.T) {
	f, err := os.Open("testdata/sample.xml")
	require.NoError(t, err)
	defer f.Close()

	sc := NewScanner(f, ParseOptions{WithFiles: true, WithContent: true})
	var recs []Record
	for {
		rec, err := sc.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		recs = append(recs, rec)
	}
	require.Len(t, recs, 6)

	omd := recs[0]
	require.Equal(t, uint64(4435982), omd.TopicID)
	require.Equal(t, "5BFBEB7C5643B9E54A66179463A1EF05B2567720", omd.InfoHash)
	require.Equal(t, 1, omd.TrackerID)
	require.Equal(t, "O.M.D. - Live Architecture & Morality & More (2007).mkv", omd.Files[0].Path)
	require.Contains(t, omd.Content, "</torrent>")
	require.Equal(t, "magnet:?xt=urn:btih:5bfbeb7c5643b9e54a66179463a1ef05b2567720&dn=Orchestral+Manoeuvres+in+The+Dark+%E2%80%A2+OMD+Live+%E2%80%A2+Architecture+and+Morality+and+More+%5B2013%2C+Synth-Pop%2C+BDRip+1080p%5D&tr=http%3A%2F%2Fbt.t-ru.org%2Fann%3Fmagnet&xl=7039207924", omd.Magnet())

	dvd := recs[1]
	require.Equal(t, []File{
		{Path: "BestOf70vol2/Best70s2.png", Size: 6527447},
		{Path: "BestOf70vol2/VIDEO_TS/VIDEO_TS.IFO", Size: 16384},
		{Path: "BestOf70vol2/VIDEO_TS/VTS_01_1.VOB", Size: 1048954880},
	}, dvd.Files)

	deleted := recs[2]
	require.True(t, deleted.Deleted)
	require.Equal(t, 0, deleted.TrackerID)
	require.Empty(t, TrackerURL(0))
	require.NotContains(t, deleted.Magnet(), "&tr=")

	jojo := recs[3]
	require.Len(t, jojo.Old, 1)
	require.Equal(t, "A8BF0E89F676733AA88B3CBEE3A37DB56BC1B1B0", jojo.Old[0].Hash)
	require.Equal(t, "http://bt4.t-ru.org/ann?magnet", TrackerURL(4))

	reamonn := recs[4]
	require.Equal(t, "Reamonn: Eleven - Live & Acoustic at the Casino [2010, Blu-ray]", reamonn.Title)

	matrix := recs[5]
	require.True(t, matrix.Deleted)
	require.NotNil(t, matrix.Dead)
	require.False(t, *matrix.Dead)
	require.Equal(t, uint64(1430), matrix.SizeMB())
}

func TestOpenXzDump(t *testing.T) {
	plain, err := os.ReadFile("testdata/sample.xml")
	require.NoError(t, err)

	dir := t.TempDir()
	xzPath := filepath.Join(dir, "sample.xml.xz")
	out, err := os.Create(xzPath)
	require.NoError(t, err)
	w, err := xz.NewWriter(out)
	require.NoError(t, err)
	_, err = w.Write(plain)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	require.NoError(t, out.Close())

	r, err := OpenDump(xzPath)
	require.NoError(t, err)
	defer r.Close()

	sc := NewScanner(r, ParseOptions{WithFiles: true})
	n := 0
	for {
		_, err := sc.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		n++
	}
	require.Equal(t, 6, n)
}

func TestForumCDATAAndCategory(t *testing.T) {
	raw := []byte(`<torrent id="1" registred_at="2020.01.02 03:04:05" unixts="1577934245" size="10">
 <title>Test</title>
 <torrent hash="AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" tracker_id="1"/>
 <forum id="100"><![CDATA[Рок-музыка - Зарубежный Rock]]></forum>
</torrent>`)
	rec, err := ParseRecord(raw, ParseOptions{})
	require.NoError(t, err)
	require.Equal(t, "Рок-музыка - Зарубежный Rock", rec.ForumName)
	require.Equal(t, CategoryMusic, RecordCategory(rec.ForumName))
	require.Equal(t, CategoryMovies, RecordCategory("Кино, Видео и ТВ - Зарубежное кино"))
	require.Equal(t, CategorySeries, RecordCategory("Сериалы - Русские сериалы"))
	require.Equal(t, CategoryGames, RecordCategory("Игры - Игры для Windows"))
	require.Empty(t, RecordCategory("Музыкальное видео - Музыкальное HD видео"))
	require.Empty(t, RecordCategory("Книги и журналы - Журналы"))
}

func TestFTSQuery(t *testing.T) {
	require.Equal(t, `"матрица" AND "1999"*`, FTSQuery("Матрица 1999"))
	require.Equal(t, `"jojo"*`, FTSQuery("JoJo"))
	require.Empty(t, FTSQuery("   "))
	require.False(t, strings.Contains(FTSQuery(`foo"bar`), `foo"bar`))
}
