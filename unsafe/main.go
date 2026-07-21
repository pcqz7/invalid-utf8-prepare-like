// Copyright 2026 PingCAP, Inc.
//
// Unsafe repro (NO client-side utf8mb4 check): binds invalid STRING into LIKE ?
// and can trigger TiKV panic (tikv#19811) on unpatched clusters.
//
// Usage:
//
//	cd tests/realtikvtest/pushdowntest/testdata/invalid_utf8_prepare_like
//	go run ./unsafe -dsn 'root@tcp(127.0.0.1:4000)/test?charset=utf8mb4'
//
// Compare with the guarded version:
//
//	go run ./safe
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"unicode/utf8"

	"invalid_utf8_prepare_like/common"
)

func main() {
	dsn := flag.String("dsn", "root@tcp(127.0.0.1:4000)/test?charset=utf8mb4&parseTime=true",
		"MySQL/TiDB DSN (must use charset=utf8mb4)")
	flag.Parse()

	raw := common.InvalidLikePattern()
	common.MustBeInvalidUTF8(raw)
	fmt.Printf("[unsafe] like pattern: len=%d hex=%s utf8.Valid=%v\n",
		len(raw), hex.EncodeToString(raw), utf8.Valid(raw))
	fmt.Println("[unsafe] binding string(raw) WITHOUT asUTF8MB4Param — may panic TiKV")

	db, err := common.OpenDB(*dsn)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer db.Close()

	if err := common.SetupTable(db); err != nil {
		log.Fatalf("setup: %v", err)
	}

	// Intentionally skip validation: same as production JDBC setString(invalid bytes).
	pattern := string(raw)
	n, err := common.RunLikeQuery(db, pattern)
	if err != nil {
		log.Fatalf("exec select: %v", err)
	}
	fmt.Printf("[unsafe] SELECT via PREPARE succeeded, matched_rows=%d\n", n)

	if err := common.RunExplain(db, pattern); err != nil {
		log.Fatalf("explain: %v", err)
	}
}
