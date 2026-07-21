# invalid-utf8-prepare-like

Standalone Go repro for binding an **invalid utf8mb4 STRING** into a server-side prepared statement:

```sql
SELECT id, col FROM test_invalid_utf8 WHERE col LIKE ? LIMIT 1
```

On unpatched TiKV this can trigger a coprocessor panic in `impl_like::like` ([tikv#19811](https://github.com/tikv/tikv/issues/19811)): malformed UTF-8 is decoded with a wrong byte width and the LIKE matcher slices past the end of the buffer.

This project has **two programs** for side-by-side comparison:

| Package | Behavior |
|---------|----------|
| `./unsafe` | Binds `string(raw)` with **no** client check — can panic TiKV |
| `./safe` | Validates with `AsUTF8MB4Param` first — rejects invalid pattern, never sends `COM_STMT_EXECUTE` |

There is no INSERT of illegal bytes into the VARCHAR column (that path returns Error 1366 by default). The illegal bytes appear only in the `LIKE ?` parameter.

## Prerequisites

- Go 1.21+
- A running TiDB + TiKV cluster (needed for `./unsafe`; `./safe` can demo rejection without a cluster)
- Default DSN: `root@tcp(127.0.0.1:4000)/test?charset=utf8mb4`

## Quick start

```bash
cd invalid_utf8_prepare_like   # or clone path of this repo

# 1) Safe client: reject invalid utf8mb4 before querying (no TiDB required)
go run ./safe

# 2) Unsafe repro: bind invalid pattern via PREPARE (needs TiDB; may crash unpatched TiKV)
go run ./unsafe -dsn 'root@tcp(127.0.0.1:4000)/test?charset=utf8mb4'
```

## What the fixture looks like

Pattern bytes: `%hello-` + `0xE4` + `%`

- Hex: `2568656c6c6f2de425`
- `0xE4` is a truncated UTF-8 lead byte (a full 3-byte sequence would need continuation bytes)
- `unicode/utf8.Valid(raw) == false`

Table seed (valid UTF-8 only):

```sql
CREATE TABLE test_invalid_utf8 (
  id  INT PRIMARY KEY,
  col VARCHAR(128) CHARACTER SET utf8mb4 COLLATE utf8mb4_bin
);
INSERT INTO test_invalid_utf8 (id, col) VALUES (1, 'hello-world');
```

## Expected results

### `go run ./safe`

```text
[safe] like pattern: len=9 hex=2568656c6c6f2de425 utf8.Valid=false
[safe] rejected by asUTF8MB4Param: invalid utf8mb4 (len=9 off=7 hex=...)
[safe] OK: did not send COM_STMT_EXECUTE — TiKV not at risk
```

Exit code `0`. No query is sent.

### `go run ./unsafe` (unpatched TiKV)

- TiDB accepts the STRING parameter (no 1366 on `LIKE ?`)
- Predicate is pushed down (`EXPLAIN` shows `cop[tikv]` + `like(...)`)
- TiKV may **FATAL** with slice out-of-range in `tidb_query_expr::impl_like::like`
- Client often sees region/unavailable style errors after the TiKV restart

### `go run ./unsafe` (TiKV with [tikv#19814](https://github.com/tikv/tikv/pull/19814) or later fix)

- Query should complete (usually `matched_rows=0`)
- No TiKV panic

## Why STRING binding matters

| Binding | Typical driver type | Effect |
|---------|---------------------|--------|
| `string(raw)` (this repro) | TypeVarString / utf8mb4 STRING | TiDB does not validate; bytes reach TiKV LIKE |
| `[]byte(raw)` | BLOB / BINARY | Different path; may hit `from_binary` / conversion errors instead |
| `INSERT` illegal bytes into VARCHAR | Column charset check | Default Error 1366 unless `tidb_skip_utf8_check=1` |

Use `string` only after `AsUTF8MB4Param` (or equivalent) when the value is text/LIKE semantics.

## Layout

```text
.
├── go.mod
├── common/          # shared pattern, AsUTF8MB4Param, setup, query helpers
├── unsafe/          # repro without client validation
└── safe/            # client-side validation before PREPARE execute
```

## Mitigation (application side)

Before binding any utf8mb4 STRING prepare argument (especially `LIKE`):

```go
pattern, err := common.AsUTF8MB4Param(raw)
if err != nil {
    return err // do not Query/Exec
}
```

Also avoid byte-wise truncation of UTF-8 titles before appending `%` (a common way to create a lone lead byte like `0xE4`).
