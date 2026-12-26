package rutrackerdb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	_ "modernc.org/sqlite"
)

const schemaVersion = "1"

// ImportOptions controls dump conversion into SQLite.
type ImportOptions struct {
	ParseOptions
	IncludeDeleted bool
	KeepCategories []string // empty = keep every forum
	BatchSize      int
	Limit          int // 0 = no limit, useful for samples
	Progress       func(imported, skipped int)
}

// SearchQuery is a fallback search over the imported dump.
type SearchQuery struct {
	Query          string
	Limit          int
	ForumID        int
	IncludeDeleted bool
	Categories     []string // empty = no category filter
}

// DB is a read-write or read-only handle to the embedded dump database.
type DB struct {
	sql *sql.DB
}

// Create opens path for writing, replacing any previous schema.
func Create(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	db := &DB{sql: sqlDB}
	if err := db.init(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return db, nil
}

// Open opens an existing database for search.
func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	return &DB{sql: sqlDB}, nil
}

func (db *DB) Close() error {
	return db.sql.Close()
}

// Ping checks that the opened file is a readable dump database.
func (db *DB) Ping() error {
	var n int
	if err := db.sql.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'torrents'`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("torrents table missing")
	}
	return nil
}

func (db *DB) init() error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=OFF",
		"PRAGMA temp_store=MEMORY",
		"PRAGMA foreign_keys=OFF",
	}
	for _, p := range pragmas {
		if _, err := db.sql.Exec(p); err != nil {
			return err
		}
	}

	stmts := []string{
		`CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS torrents (
			topic_id INTEGER PRIMARY KEY,
			registered_at INTEGER NOT NULL,
			size INTEGER NOT NULL,
			title TEXT NOT NULL,
			info_hash TEXT NOT NULL,
			tracker_id INTEGER NOT NULL,
			forum_id INTEGER NOT NULL,
			forum_name TEXT NOT NULL,
			deleted INTEGER NOT NULL DEFAULT 0,
			dead INTEGER,
			content TEXT,
			old_json TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS files (
			topic_id INTEGER NOT NULL,
			path TEXT NOT NULL,
			size INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS files_topic ON files(topic_id)`,
		`CREATE INDEX IF NOT EXISTS torrents_hash ON torrents(info_hash)`,
		`CREATE INDEX IF NOT EXISTS torrents_forum ON torrents(forum_id)`,
		`CREATE INDEX IF NOT EXISTS torrents_deleted ON torrents(deleted)`,
		`CREATE VIRTUAL TABLE IF NOT EXISTS torrents_fts USING fts5(
			title,
			content='torrents',
			content_rowid='topic_id',
			tokenize='unicode61 remove_diacritics 2'
		)`,
	}
	for _, stmt := range stmts {
		if _, err := db.sql.Exec(stmt); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
	}
	_, err := db.sql.Exec(`INSERT OR REPLACE INTO meta(key, value) VALUES ('schema_version', ?)`, schemaVersion)
	return err
}

// Import streams dump records into the database.
func (db *DB) Import(r io.Reader, opt ImportOptions) (imported, skipped int, err error) {
	if opt.BatchSize <= 0 {
		opt.BatchSize = 2000
	}
	sc := NewScanner(r, opt.ParseOptions)
	batch := make([]Record, 0, opt.BatchSize)

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := db.insertBatch(batch, opt.WithFiles); err != nil {
			return err
		}
		batch = batch[:0]
		if opt.Progress != nil {
			opt.Progress(imported, skipped)
		}
		return nil
	}

	for {
		if opt.Limit > 0 && imported >= opt.Limit {
			break
		}
		rec, nextErr := sc.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return imported, skipped, nextErr
		}
		if rec.Deleted && !opt.IncludeDeleted {
			skipped++
			continue
		}
		if !keepCategory(rec.ForumName, opt.KeepCategories) {
			skipped++
			continue
		}
		batch = append(batch, rec)
		imported++
		if len(batch) >= opt.BatchSize {
			if err := flush(); err != nil {
				return imported, skipped, err
			}
		}
	}
	if err := flush(); err != nil {
		return imported, skipped, err
	}
	if _, err := db.sql.Exec(`INSERT INTO torrents_fts(torrents_fts) VALUES('rebuild')`); err != nil {
		return imported, skipped, fmt.Errorf("fts rebuild: %w", err)
	}
	if _, err := db.sql.Exec(`PRAGMA synchronous=NORMAL`); err != nil {
		return imported, skipped, err
	}
	if _, err := db.sql.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return imported, skipped, err
	}
	if opt.Progress != nil {
		opt.Progress(imported, skipped)
	}
	return imported, skipped, nil
}

func (db *DB) insertBatch(recs []Record, withFiles bool) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	insertTorrent, err := tx.Prepare(`INSERT OR REPLACE INTO torrents(
		topic_id, registered_at, size, title, info_hash, tracker_id,
		forum_id, forum_name, deleted, dead, content, old_json
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer insertTorrent.Close()

	insertFile, err := tx.Prepare(`INSERT INTO files(topic_id, path, size) VALUES (?, ?, ?)`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer insertFile.Close()

	for _, rec := range recs {
		var dead any
		if rec.Dead != nil {
			if *rec.Dead {
				dead = 1
			} else {
				dead = 0
			}
		}
		var oldJSON any
		if len(rec.Old) > 0 {
			b, mErr := json.Marshal(rec.Old)
			if mErr != nil {
				tx.Rollback()
				return mErr
			}
			oldJSON = string(b)
		}
		var content any
		if rec.Content != "" {
			content = rec.Content
		}
		if _, err := insertTorrent.Exec(
			rec.TopicID, rec.Registered, rec.Size, rec.Title, rec.InfoHash, rec.TrackerID,
			rec.ForumID, rec.ForumName, boolToInt(rec.Deleted), dead, content, oldJSON,
		); err != nil {
			tx.Rollback()
			return err
		}
		if withFiles {
			if _, err := tx.Exec(`DELETE FROM files WHERE topic_id = ?`, rec.TopicID); err != nil {
				tx.Rollback()
				return err
			}
			for _, f := range rec.Files {
				if _, err := insertFile.Exec(rec.TopicID, f.Path, f.Size); err != nil {
					tx.Rollback()
					return err
				}
			}
		}
	}
	return tx.Commit()
}

// Search runs an FTS5 query over titles and returns matching records without file lists.
func (db *DB) Search(q SearchQuery) ([]Record, error) {
	match := FTSQuery(q.Query)
	if match == "" {
		return nil, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 40
	}

	var b strings.Builder
	b.WriteString(`SELECT t.topic_id, t.registered_at, t.size, t.title, t.info_hash, t.tracker_id,
		t.forum_id, t.forum_name, t.deleted, t.dead, t.old_json
		FROM torrents_fts
		JOIN torrents t ON t.topic_id = torrents_fts.rowid
		WHERE torrents_fts MATCH ?`)
	args := []any{match}
	if !q.IncludeDeleted {
		b.WriteString(` AND t.deleted = 0`)
	}
	if q.ForumID > 0 {
		b.WriteString(` AND t.forum_id = ?`)
		args = append(args, q.ForumID)
	}
	if names := categoryForumNames(q.Categories); len(q.Categories) > 0 {
		if len(names) == 0 {
			return nil, nil
		}
		b.WriteString(` AND (`)
		for i, name := range names {
			if i > 0 {
				b.WriteString(` OR `)
			}
			// Match ForumCategory: exact top-level name or "Name - subsection".
			// Prefix LIKE would also hit "Музыкальное видео" for "Музыка".
			b.WriteString(`t.forum_name = ? OR t.forum_name LIKE ?`)
			args = append(args, name, name+" - %")
		}
		b.WriteString(`)`)
	}
	b.WriteString(` ORDER BY bm25(torrents_fts) LIMIT ?`)
	args = append(args, limit)

	rows, err := db.sql.Query(b.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Record
	for rows.Next() {
		rec, err := scanRecord(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// Get returns one torrent by topic id, including files and optional content.
func (db *DB) Get(topicID uint64) (Record, error) {
	row := db.sql.QueryRow(`SELECT topic_id, registered_at, size, title, info_hash, tracker_id,
		forum_id, forum_name, deleted, dead, old_json, content
		FROM torrents WHERE topic_id = ?`, topicID)
	rec, err := scanRecord(row, true)
	if err != nil {
		return Record{}, err
	}
	files, err := db.loadFiles(topicID)
	if err != nil {
		return Record{}, err
	}
	rec.Files = files
	return rec, nil
}

// GetByHash looks up a torrent by infohash.
func (db *DB) GetByHash(hash string) (Record, error) {
	var id uint64
	err := db.sql.QueryRow(`SELECT topic_id FROM torrents WHERE info_hash = ?`, strings.ToUpper(hash)).Scan(&id)
	if err != nil {
		return Record{}, err
	}
	return db.Get(id)
}

// Count returns the number of stored torrents.
func (db *DB) Count() (int, error) {
	var n int
	err := db.sql.QueryRow(`SELECT COUNT(*) FROM torrents`).Scan(&n)
	return n, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRecord(row rowScanner, withContent bool) (Record, error) {
	var rec Record
	var deleted int
	var dead sql.NullInt64
	var oldJSON sql.NullString
	var content sql.NullString

	dest := []any{
		&rec.TopicID, &rec.Registered, &rec.Size, &rec.Title, &rec.InfoHash, &rec.TrackerID,
		&rec.ForumID, &rec.ForumName, &deleted, &dead, &oldJSON,
	}
	if withContent {
		dest = append(dest, &content)
	}
	if err := row.Scan(dest...); err != nil {
		return Record{}, err
	}
	rec.Deleted = deleted != 0
	if dead.Valid {
		v := dead.Int64 != 0
		rec.Dead = &v
	}
	if oldJSON.Valid && oldJSON.String != "" {
		_ = json.Unmarshal([]byte(oldJSON.String), &rec.Old)
	}
	if withContent && content.Valid {
		rec.Content = content.String
	}
	return rec, nil
}

func (db *DB) loadFiles(topicID uint64) ([]File, error) {
	rows, err := db.sql.Query(`SELECT path, size FROM files WHERE topic_id = ?`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []File
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.Path, &f.Size); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
