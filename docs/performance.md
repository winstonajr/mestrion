# Backup performance

The default backup path uses one hash worker. Set `--jobs N` to hash files concurrently; `N` must be positive. Tar entries are still emitted in the same planned order, so worker scheduling does not reorder the archive contents.

Run the large-home backup and archive verification benchmarks with:

```sh
make bench-backup
```

The benchmarks report allocations and throughput for a synthetic home containing 64 session files. Use `go test -run='^$' -bench . -benchmem ./internal/backup` to run any additional package benchmarks.

CI measures statement coverage from the race-enabled test run and enforces a 65% total floor. Locally, run `make coverage-check`.
