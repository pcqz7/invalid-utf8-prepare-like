// Copyright 2026 PingCAP, Inc.
//
// Safe variant: validate with asUTF8MB4Param before binding LIKE ?.
// Invalid patterns are rejected in the client and never reach TiKV.
//
// Usage:
//
//	cd tests/realtikvtest/pushdowntest/testdata/invalid_utf8_prepare_like
//	go run ./safe -dsn 'root@tcp(127.0.0.1:4000)/test?charset=utf8mb4'
//
// Compare with the unsafe repro (can panic unpatched TiKV):
//
//	go run ./unsafe
package main

import (
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"
	"unicode/utf8"

	"invalid_utf8_prepare_like/common"
)

func main() {
	dsn := flag.String("dsn", "root@tcp(127.0.0.1:4000)/test?charset=utf8mb4&parseTime=true",
		"MySQL/TiDB DSN (must use charset=utf8mb4)")
	flag.Parse()

	raw := common.InvalidLikePattern()
	common.MustBeInvalidUTF8(raw)
	fmt.Printf("[safe] like pattern: len=%d hex=%s utf8.Valid=%v\n",
		len(raw), hex.EncodeToString(raw), utf8.Valid(raw))

	pattern, err := common.AsUTF8MB4Param(raw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[safe] rejected by asUTF8MB4Param: %v\n", err)
		fmt.Println("[safe] OK: did not send COM_STMT_EXECUTE — TiKV not at risk")
		os.Exit(0)
	}

	// Reachable only if fixture becomes valid; keep path for comparison completeness.
	db, err := common.OpenDB(*dsn)
	if err != nil {
		log.Fatalf("open: %v", err)
	}
	defer db.Close()
	if err := common.SetupTable(db); err != nil {
		log.Fatalf("setup: %v", err)
	}
	n, err := common.RunLikeQuery(db, pattern)
	if err != nil {
		log.Fatalf("exec select: %v", err)
	}
	fmt.Printf("[safe] SELECT via PREPARE succeeded, matched_rows=%d\n", n)
}
