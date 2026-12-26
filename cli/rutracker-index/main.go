// Утилита собирает embedded SQLite-индекс из XML-дампа RuTracker
// (resources/rutracker-*.xml.xz) для fallback-поиска без живого сайта.
//
//	go run ./cli/rutracker-index import -in resources/rutracker-20260927.xml.xz -out /var/lib/rms/rutracker.db
//	go run ./cli/rutracker-index search -db /var/lib/rms/rutracker.db -query "Матрица"
//	go run ./cli/rutracker-index get -db /var/lib/rms/rutracker.db -id 4435982
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/RacoonMediaServer/rms-media-discovery/pkg/rutrackerdb"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "import":
		err = cmdImport(os.Args[2:])
	case "search":
		err = cmdSearch(os.Args[2:])
	case "get":
		err = cmdGet(os.Args[2:])
	case "help", "-h", "--help":
		usage()
		return
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %s\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `rutracker-index — импорт XML-дампа RuTracker в SQLite и поиск по нему

Команды:
  import  прочитать .xml/.xml.xz и записать базу
  search  полнотекстовый поиск по названиям
  get     показать раздачу, magnet и список файлов

Примеры:
  rutracker-index import -in resources/rutracker-20260927.xml.xz -out rutracker.db -keep movies,series,music,games
  rutracker-index search -db rutracker.db -query "Оппенгеймер 2023" -limit 10
  rutracker-index get -db rutracker.db -id 4435982
`)
}

func cmdImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ExitOnError)
	in := fs.String("in", "", "путь к дампу .xml или .xml.xz")
	out := fs.String("out", "rutracker.db", "путь к SQLite базе")
	withFiles := fs.Bool("with-files", true, "сохранять список файлов раздачи")
	withContent := fs.Bool("with-content", false, "сохранять оформление раздачи (сильно увеличивает базу)")
	includeDeleted := fs.Bool("include-deleted", false, "импортировать удалённые раздачи")
	keep := fs.String("keep", "", "оставить только разделы: movies,series,music,games")
	limit := fs.Int("limit", 0, "импортировать только первые N записей (для проверки)")
	fs.Parse(args)

	keepCategories, err := rutrackerdb.ParseCategories(*keep)
	if err != nil {
		return err
	}

	if *in == "" {
		return fmt.Errorf("-in is required")
	}

	src, err := rutrackerdb.OpenDump(*in)
	if err != nil {
		return err
	}
	defer src.Close()

	_ = os.Remove(*out)
	_ = os.Remove(*out + "-wal")
	_ = os.Remove(*out + "-shm")

	db, err := rutrackerdb.Create(*out)
	if err != nil {
		return err
	}
	defer db.Close()

	start := time.Now()
	imported, skipped, err := db.Import(src, rutrackerdb.ImportOptions{
		ParseOptions: rutrackerdb.ParseOptions{
			WithFiles:   *withFiles,
			WithContent: *withContent,
		},
		IncludeDeleted: *includeDeleted,
		KeepCategories: keepCategories,
		Limit:          *limit,
		Progress: func(imported, skipped int) {
			fmt.Fprintf(os.Stderr, "imported %d, skipped %d, elapsed %s\n", imported, skipped, time.Since(start).Truncate(time.Second))
		},
	})
	if err != nil {
		return err
	}
	fmt.Printf("done: imported %d, skipped %d, db %s, elapsed %s\n", imported, skipped, *out, time.Since(start).Truncate(time.Millisecond))
	return nil
}

func cmdSearch(args []string) error {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	dbPath := fs.String("db", "rutracker.db", "путь к SQLite базе")
	query := fs.String("query", "", "поисковый запрос")
	limit := fs.Int("limit", 20, "максимум результатов")
	forum := fs.Int("forum", 0, "фильтр по id форума")
	includeDeleted := fs.Bool("include-deleted", false, "показывать удалённые раздачи")
	fs.Parse(args)

	if *query == "" {
		return fmt.Errorf("-query is required")
	}

	db, err := rutrackerdb.Open(*dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	results, err := db.Search(rutrackerdb.SearchQuery{
		Query:          *query,
		Limit:          *limit,
		ForumID:        *forum,
		IncludeDeleted: *includeDeleted,
	})
	if err != nil {
		return err
	}
	fmt.Printf("found %d\n", len(results))
	for i, rec := range results {
		fmt.Printf("%2d. [%d] %s\n    %d MB | forum %d | %s\n    %s\n",
			i+1, rec.TopicID, rec.Title, rec.SizeMB(), rec.ForumID, rec.InfoHash, rec.Magnet())
	}
	return nil
}

func cmdGet(args []string) error {
	fs := flag.NewFlagSet("get", flag.ExitOnError)
	dbPath := fs.String("db", "rutracker.db", "путь к SQLite базе")
	id := fs.Uint64("id", 0, "id топика")
	hash := fs.String("hash", "", "infohash раздачи")
	fs.Parse(args)

	db, err := rutrackerdb.Open(*dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	var rec rutrackerdb.Record
	switch {
	case *id != 0:
		rec, err = db.Get(*id)
	case *hash != "":
		rec, err = db.GetByHash(*hash)
	default:
		return fmt.Errorf("set -id or -hash")
	}
	if err != nil {
		return err
	}

	fmt.Printf("id:       %d\n", rec.TopicID)
	fmt.Printf("title:    %s\n", rec.Title)
	fmt.Printf("size:     %d bytes (%d MB)\n", rec.Size, rec.SizeMB())
	fmt.Printf("hash:     %s\n", rec.InfoHash)
	fmt.Printf("tracker:  %d %s\n", rec.TrackerID, rutrackerdb.TrackerURL(rec.TrackerID))
	fmt.Printf("forum:    %d %s\n", rec.ForumID, rec.ForumName)
	fmt.Printf("deleted:  %v\n", rec.Deleted)
	fmt.Printf("detail:   %s\n", rec.DetailURL())
	fmt.Printf("magnet:   %s\n", rec.Magnet())
	if len(rec.Old) > 0 {
		fmt.Printf("old:\n")
		for _, o := range rec.Old {
			fmt.Printf("  %s %s\n", o.Hash, o.Title)
		}
	}
	fmt.Printf("files:    %d\n", len(rec.Files))
	for _, f := range rec.Files {
		fmt.Printf("  %10d  %s\n", f.Size, f.Path)
	}
	return nil
}
