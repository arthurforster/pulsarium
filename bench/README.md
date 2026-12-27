# Measurements

Measured on 2026-12-25 against kaarlyz/mi-fitness-mcp, commit `e950e01`, which was only changed to use the artificial cloud. Both ran as HTTP services in Docker with one CPU each and no internet, with 366 days of artificial data (heart rate every minute). The machine was a **cloud VM**. Times on other hardware differ. Each line is a single run, except for the queries.

| | Original | This service |
|---|---|---|
| Idle for 31 min, CPU time | 3.1 s | 0.13 s (with health checks) |
| Idle, RAM | 80 MB | 24 MB (14 MB in an earlier run without large queries before) |
| Idle, written | 0 | 0 |
| First sync, CPU time | 56 s | 10 s |
| First sync, peak RAM | 406 MB | 44 MB |
| First sync, written | 339 MB | 64 MB (with backup) |
| Normal sync, CPU time | 0.20 s | 0.09 s |
| Normal sync, duration | 0.3 s | 0.1 s |
| Normal sync, peak RAM | 80 MB | 27 MB |
| Normal sync, written | 1.1 MB | 0.4 MB |
| Database | 228 MB | 21 MB |
| Image on disk | 228 MB | 21 MB |

The normal sync found six hours of new data. This service looks back three days for that, the original only one. The durations contain no real network time to Xiaomi.

## Queries (median over HTTP)

| | Original | This service |
|---|---|---|
| Heart rate, 1 day, single values | 127 ms | 4 ms |
| Sleep, 30 nights | 11 ms | 3 ms |
| Workouts, 90 days | 8 ms | 2 ms |
| Heart rate, 30 days, per day | not available | 16 ms |
| Overview, 31 days | not available | 26 ms |
| Heart rate, 1 year, per month | not available | 185 ms |
| Heart rate, 1 year, per hour, first 200 rows | not available | 250 ms |

Only queries over a whole year of heart rate take longer than 100 ms, because they read about 526,000 values. Precalculated days would fix that, but need more code and more writes.

## Summary and several people

Measured later on the same kind of machine, without Docker, with `GOMEMLIMIT=64MiB` as in the image and a year of data per person.

| | |
|---|---|
| `summary`, 7 days | 38 ms, 972 characters |
| `summary`, 30 days | 54 ms, 985 characters |
| `summary`, 90 days | 146 ms, 985 characters |
| `daily_overview`, 31 days | 31 ms, 16,112 characters |
| First sync with 3 years of data, about 2.6 million rows | 24 s, 25 s CPU, 38 MB RAM, 62 MB database |
| RAM after the start with 10 people | 18 MB |
| RAM after large queries about all people in a few seconds | 64 MB (163 MB before the caches were reduced) |

A summary of 90 days reads 180 days of heart rate, which takes longer than 100 ms.

## Repeat

```sh
go run ./cmd/fakecloud
go build -tags bench -o mi-bench ./cmd/pulsarium
BENCH_URL=http://127.0.0.1:18900 MI_USER_ID=42 MI_PASS_TOKEN=bench \
  MCP_TOKEN=$(openssl rand -hex 32) DATA_DIR=$(mktemp -d) INITIAL_DAYS=365 ./mi-bench
```

Normal builds do not contain `BENCH_URL` and can only talk to Xiaomi.
