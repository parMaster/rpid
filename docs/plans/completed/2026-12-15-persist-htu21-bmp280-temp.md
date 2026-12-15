# Persist HTU21 humidity/temp and BMP280 temp to SQLite

**Goal:** rpid saves every sensor reading to SQLite, and the Oct 3 – Dec 15 history that lives only in memory gets saved there too.

**Kind of change:** feature (plus a one-off data backfill and a deploy to pi4)

## Intent

Today only some readings reach SQLite: CPU temp and fan rpm (`main`), pressure (`bmp280`) and load average (`system`). HTU21 humidity and temp and BMP280 temp go to the in-memory buffers only. `/charts` shows them, and a restart loses them. This change makes both modules write those readings on every `Collect()`, the same way pressure is written. It also imports the readings rpid has collected since its Oct 3 start, using the `/fullData` snapshot, so the restart for the deploy loses nothing.

## Decisions

- **Human units in SQLite** — HTU21 `humidity` in % (memory holds per-mille: 246 → 24.6), HTU21 `temp` in °C (memory holds m°C: 22873 → 22.87), BMP280 `temp` in °C (memory already holds °C). Values are written with 2 decimals, like pressure (`ShortFloat.String()`). The in-memory units and `/fullData` stay unchanged, so `/charts` keeps working.
- **Table layout** — new table `htu21` with topics `humidity` and `temp`. Topic `temp` goes into the existing `bmp280` table. The store creates the `htu21` table on first write (`moduleActive`).
- **HTU21 gets a store** — `LoadHtu21Reporter` takes the store the way `LoadBmp280Reporter` does. With no store configured, it behaves as today.
- **Backfill timestamps come from stored pressure rows, not from `/fullData`'s `Dates`** — `/fullData` makes the dates by counting back one minute per point from now. They are 46 minutes off already. The BMP280 module appends to memory and writes pressure to the DB in the same `Collect()`. So in-memory point *i* pairs with the *i*-th `bmp280` pressure row (by rowid) since the process started. Checked: the in-memory series starts at rowid 886042 (`2026-10-03 12:50`, value 1019.24). The snapshot holds 104,598 points, and the DB holds exactly 104,598 rows from 886042 to the snapshot time.
- **Backfill is a one-off Python script, run on pi4** — it uses `python3` and the stdlib `sqlite3`, both on the Pi. It lives next to the snapshots in `/home/gusto/rpid-backup/`, not in the rpid repo, because it is never run again. HTU21 and BMP280 points share the index, because both modules are collected in the same loop. The script asserts that each pressure value matches.
- **Switch to pure-Go `modernc.org/sqlite`, cross-compile with plain Go** — `mattn/go-sqlite3` is the only reason rpid needs cgo. With modernc, mini builds the Pi binary using `CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build`, and the binary is static, so the Pi's glibc doesn't matter. Docker with a C cross-compiler was dropped as needless weight. Skip `make build`: it sends `chart_tpl.js` to an outside minifier, and that file isn't changing.
- **Out: capping memory and filling `/charts` from the DB** — the user chose to persist only for now.

## Constraints / out of scope

- The SQLite schema and the existing topics stay as they are. `/view` and `/viewData` keep working.
- No change to `/fullData`, `/charts`, or the in-memory buffers (they still grow without a limit).
- The rpid repo has uncommitted local edits (`config/config.yml`, `dist/rpid.service`, untracked `cmd/`, `config/*.yml`). Leave them alone and don't commit them.
- The live DB is the only copy of 3.5 years of data. Back it up before the backfill.

## Traps

- `DateTime` is local time at minute resolution. On 2026-10-25 the 03:00–03:59 hour repeats because of the DST change, so `DateTime` isn't unique. Align by rowid order, never by `DateTime`. Also, `View` keys rows by `DateTime`, so it collapses those duplicates (existing behavior, leave it). (`storage/sqlite/storage.go`, `View`)
- The `bmp280` rows from 12:04 to 12:25 on Oct 3 belong to an earlier rpid run. The current run starts at rowid 886042. Don't align from the first row of the day.
- Pressure in memory and in the DB both go through `ShortFloat`, 2 decimals. So the string form of the snapshot value equals the DB `Value` exactly. A mismatch means the alignment is off, so stop. (`mod-system.go`, `ShortFloat`; `mod-bmp280.go`, `Collect`)
- If `Collect()` errors, nothing is appended or written for that minute, so pairs still line up. If `store.Write` fails after the append, memory has a point and the DB doesn't. The assert will catch that.
- `Store.Write` fills `DateTime` with `time.Now()` only when it's empty, so the backfill can't reuse `Write` without passing the time. In Python, use plain `INSERT`s in one transaction.
- `/viewData/{module}` caches for 60 s, and `View` reads the whole table. The `htu21` table will hold about 210k rows after the backfill, which is the same scale as `bmp280`, so no new load problem.
- `mattn/go-sqlite3` builds fine with `CGO_ENABLED=0`, but every open fails at runtime with "requires cgo". A clean build doesn't prove the switch: run the storage tests with `CGO_ENABLED=0`. (`storage/sqlite/storage.go`, import + `NewStorage`)
- The driver name changes: modernc registers `sqlite`, and mattn registers `sqlite3`. (`NewStorage`, `sql.Open`)
- The live DSN is `file:/etc/rpid/data.db?mode=rwc&_journal_mode=WAL`. `_journal_mode` is a mattn-only parameter, and modernc uses `_pragma=journal_mode(WAL)`. The live DB is already in WAL mode, which the file keeps, so the old parameter is harmless. Still, check that modernc opens this exact DSN without an error, and switch to the modernc form in `/etc/rpid/config.yml` on the Pi and in the README. The repo's `config/config.yml` has uncommitted edits, so ask before touching it.

## Definition of Done

- [x] HTU21 `Collect()` writes `humidity` (%) and `temp` (°C) to table `htu21` — proof: a unit test with a fake or temporary SQLite store sees both rows with the converted values.
- [x] BMP280 `Collect()` also writes `temp` (°C) next to `pressure` — proof: a unit test, or the live check below.
- [x] With no store, both modules still work — proof: a test, or a look at the code path.
- [x] rpid uses `modernc.org/sqlite`, and `mattn/go-sqlite3` is gone from `go.mod` — proof: `CGO_ENABLED=0 go test ./...` passes, storage tests included.
- [x] The arm64 binary runs on pi4 and reads the live DB — proof: `file` says statically linked, `systemctl status rpid` is active, and `/viewData/bmp280` returns pressure from 2023-03-29. (`/viewData/main` answers 501 because `main` isn't a module, which is old behavior.)
- [x] A fresh snapshot is taken just before the stop — proof: `fullData-<ts>.json` in `/home/gusto/rpid-backup/` and on pi4, with point count ≥ 104,598.
- [x] The DB is backed up before the backfill — proof: `sqlite3 /etc/rpid/data.db ".backup /etc/rpid/data-pre-backfill.db"`, and `PRAGMA integrity_check` on the copy says `ok`.
- [x] The backfill imports every point with real timestamps — proof: the script reports N pairs matched and 0 mismatches. `htu21` has N rows per topic, and `bmp280` has N `temp` rows, from `2026-10-03 12:50` to the stop.
- [x] Live rows keep coming in after the restart — proof: `htu21` humidity/temp rows and `bmp280` temp rows appear every minute from 03:22 on. They continue smoothly from the backfilled values. (`rpid.log` has no sensor lines to compare with, because debug logging is off.)

## Work order

1. Swap the driver first and get the existing tests green with `CGO_ENABLED=0`. Then add the new writes and tests, and build the arm64 binary on mini.
2. On pi4: final snapshot → `systemctl stop rpid` → DB backup → install the binary → run the backfill → `systemctl start rpid`.

```
snapshot ──> stop ──> backup DB ──> install binary ──> backfill ──> start
   (memory still alive)       (rpid down: a few minutes, no rows lost from memory)
```

## Wrap-up

- [x] full test suite passes: `go test ./...`
- [x] linter passes: `golangci-lint run ./...` (no new issues; the 20 old `errcheck` issues stay, as the user said)
- [x] README.md updated: list what each module stores and in which units
- [x] move this plan to `docs/plans/completed/` (`mkdir -p docs/plans/completed && mv docs/plans/2026-12-15-persist-htu21-bmp280-temp.md docs/plans/completed/`)
- [x] single commit: code + README + plan move (not the unrelated local edits)

## Post-Completion

- Keep `/home/gusto/rpid-backup/` (snapshots + backfill script) and `/etc/rpid/data-pre-backfill.db` until the user OKs deleting them.
