# Query logger package declaration

`internal/querylog/querylog.go` declared `package main`, which made Go treat
the directory as a program rather than an importable package. Building the
application therefore failed with `import
"github.com/amirphl/Yamata-no-Orochi/internal/querylog" is a program, not an
importable package` and `undefined: querylog` at the `main.go` call sites.

The file now declares `package querylog`, and `main.go` imports it again. The
package continues to provide the asynchronous JSON-lines query logger used by
`queryLogger` and the `SetLogger`/`LogQuery` helpers.

Shutdown handling in `main.go` now registers the query logger close once the
application initializes, skips it when no logger exists, and logs a flush or
close error instead of discarding it.

Tests in `internal/querylog/querylog_test.go` cover slow-query and error
logging, skipping fast successful queries, the package-level helper, and the
no-op path when no logger is registered. Runtime output `queries.jsonl` is now
ignored by Git.
