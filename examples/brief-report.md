Measure how much the `readings` table has grown since 2026-12-18 and report it. This is a check, not a change: build nothing, open no PR, change no data.

Baseline, measured on 2026-12-18 at 14:20 UTC on this machine:
- total size (table, indexes, toast): 1843200000 bytes (1758 MB)
- rows: 41280113
- commands used, from the repo root:
    psql "service=gauges" -Atc "select pg_total_relation_size('readings')"
    psql "service=gauges" -Atc "select count(*) from readings"
  The `gauges` service is defined in ~/.pg_service.conf. Its role can only read.

What to do:
1. Run the same two commands. Note the UTC time.
2. Work out the growth in bytes, in rows, and per day since the baseline.
3. At that rate, say when the table reaches 10 GB. The volume it lives on is 20 GB.
4. Run this and name the three largest parts of the table:
    psql "service=gauges" -Atc "select relname, pg_total_relation_size(oid) from pg_class where relname like 'readings%' order by 2 desc limit 3"

Done means a report holding: both measurements with their times, the growth, the per-day rate, the date for 10 GB, and one line of advice (do nothing, add retention, or partition).

Waits for the user: any change to the table, to retention, or to the volume. Do not run VACUUM FULL, DELETE or any DDL.

If psql cannot connect, try once more after ten minutes. Then stop and send the "need the user" notice with the exact error.

Scheduled with:
    kickoff add readings-growth +3w brief-report.md --no-methodology --report
