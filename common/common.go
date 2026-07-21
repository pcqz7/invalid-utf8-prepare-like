// Copyright 2026 PingCAP, Inc.
//
package common

import (
	"database/sql"
	"encoding/hex"
	"fmt"
	"unicode/utf8"

	_ "github.com/go-sql-driver/mysql"
)

// InvalidLikePattern is "%hello-\xE4%": truncated UTF-8 lead byte before '%'.
func InvalidLikePattern() []byte {
	raw := []byte("%hello-")
	return append(raw, 0xE4, '%')
}

func MustBeInvalidUTF8(raw []byte) {
	if utf8.Valid(raw) {
		panic(fmt.Sprintf("fixture unexpectedly valid utf8: hex=%s", hex.EncodeToString(raw)))
	}
}

func OpenDB(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func SetupTable(db *sql.DB) error {
	if _, err := db.Exec("DROP TABLE IF EXISTS test_invalid_utf8"); err != nil {
		return err
	}
	if _, err := db.Exec(`CREATE TABLE test_invalid_utf8 (
		id  INT PRIMARY KEY,
		col VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin
	)`); err != nil {
		return err
	}
	_, err := db.Exec("INSERT INTO test_invalid_utf8 (id, col) VALUES (1, 'hello-world')")
	return err
}

// AsUTF8MB4Param validates bytes before binding as a utf8mb4 STRING parameter.
func AsUTF8MB4Param(b []byte) (string, error) {
	if !utf8.Valid(b) {
		return "", fmt.Errorf("invalid utf8mb4 (len=%d off=%d hex=%s)",
			len(b), firstInvalidUTF8Offset(b), hex.EncodeToString(b))
	}
	return string(b), nil
}

func firstInvalidUTF8Offset(b []byte) int {
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size == 1 {
			return i
		}
		i += size
	}
	return -1
}

func RunLikeQuery(db *sql.DB, pattern string) (matched int, err error) {
	stmt, err := db.Prepare("SELECT id, col FROM test_invalid_utf8 WHERE col LIKE ? LIMIT 1")
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	rows, err := stmt.Query(pattern)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	for rows.Next() {
		var id int
		var col string
		if err := rows.Scan(&id, &col); err != nil {
			return matched, err
		}
		fmt.Printf("row: id=%d col=%q\n", id, col)
		matched++
	}
	return matched, rows.Err()
}

func RunExplain(db *sql.DB, pattern string) error {
	stmt, err := db.Prepare("EXPLAIN SELECT id, col FROM test_invalid_utf8 WHERE col LIKE ? LIMIT 1")
	if err != nil {
		return err
	}
	defer stmt.Close()

	rows, err := stmt.Query(pattern)
	if err != nil {
		return err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	vals := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	fmt.Println("EXPLAIN:")
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		line := ""
		for i, c := range cols {
			if i > 0 {
				line += " | "
			}
			line += c + "=" + vals[i].String
		}
		fmt.Println(" ", line)
	}
	return rows.Err()
}
