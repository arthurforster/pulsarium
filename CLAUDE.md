# Rules for this project

They apply to every change, by people and by AI assistants. [CONTRIBUTING.md](CONTRIBUTING.md) has the details for building and testing, [docs/architecture.md](docs/architecture.md) the structure.

## Priorities

1. Security and correct data.
2. Little computing time, little memory, few disk accesses.
3. Setup and use as simple as possible.

## Efficiency

| Target | Value |
|---|---|
| Idle | practically 0 % CPU, no polling, no busy loops |
| Memory | under 100 MB |
| Normal sync | under 2 s of CPU time |
| Typical query | under 100 ms |

- Measure, do not claim. If a target is missed, name the cause.
- Optimize only what a measurement shows to matter. Keep the code simple.
- Syncs are incremental with a small overlap. Never two at the same time.
- Writes are batched. Check the plan of new queries with `EXPLAIN QUERY PLAN`.
- Hard disks must be able to sleep: everything that is written goes to `DATA_DIR`.

## Data

- Missing values are missing. Never return 0 or an estimate for them.
- Every answer states how old the data is.
- MCP answers are compact, because each one costs tokens: summarize in SQL, limit the rows, load details only on request.
- Values of different devices are kept apart.
- Do not claim that a device works before a real sync was compared with its app.

## Quality

- Finished work, not drafts: clear structure, one way to do a thing, names that explain themselves, no leftovers.
- Every new behavior and every fix has a test, in particular clock changes, sleep across midnight, duplicates, corrections, network errors, expired logins and restarts during a sync.
- Before a change is done: linters, tests, then a critical look at the whole diff with fresh eyes.
- A new dependency needs a good reason.
- Other projects are sources of knowledge, not of trust: read their code before running it.

## Safety

- Never ask for, print, log or commit passwords, tokens or real health data. Never read `.env`.
- Nothing personal in the repository: no private domains, paths or names.
- A release needs the explicit approval of the maintainer. CI minutes are limited: run the checks locally.
