package store

import (
	"database/sql"

	_ "modernc.org/sqlite" // pure-Go SQLite driver: no cgo, no server
)

// Open opens (creating if needed) the SQLite file. The schema comes from the
// Atlas migrations in db/migrations: run `make migrate` first.
func Open(path string) (*sql.DB, error) {
	// busy_timeout: the server and the sync job share the file.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite is a single writer; keeps the example simple
	return db, db.Ping()
}
