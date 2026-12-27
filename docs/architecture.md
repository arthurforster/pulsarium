# Architecture

One process, one SQLite file per person, few dependencies in Go: the official [MCP SDK](https://github.com/modelcontextprotocol/go-sdk), [SQLite without cgo](https://gitlab.com/cznic/sqlite) and an encoder for [QR codes](https://pkg.go.dev/rsc.io/qr).

```
Xiaomi cloud ──► xiaomi ──► health ──► store ──► query ──► mcpserver ──► MCP client
                (protocol)  (parsing)  (SQLite)  (answers)   (HTTP)
                     └──────── syncer ────┘
                         (when and what)

Huawei cloud ──► huawei ──► store

Phone (app in android) ──► phone ──► store
```

| Package | Task |
|---|---|
| `cmd/pulsarium` | Command line, start and stop |
| `internal/config` | Settings from the environment |
| `internal/localtime` | Calendar days and daily times across clock changes |
| `internal/cloud` | What all clouds need: allowed hosts, retries, limit of requests, kinds of errors |
| `internal/xiaomi` | Login, encryption and paging of the clouds of Mi Fitness and Xiaomi Home |
| `internal/huawei` | Tokens and records of the cloud of Huawei Health |
| `internal/health` | Typed values, and the conversion of Xiaomi's records into them |
| `internal/store` | Schema, writes, state of the syncs, backups |
| `internal/syncer` | Schedule, lock, overlap, what to do after an error |
| `internal/query` | Read-only questions to the database |
| `internal/people` | Members of a family with their data, accounts and keys |
| `internal/phone` | Uploads from phones, QR code and link for the app |
| `internal/web`, `web` | Web interface: API in Go, pages in Svelte, download of the app |
| `android` | App that reads Health Connect and sends it, and does the login at Huawei |
| `internal/auth` | Keys, links and sessions, all derived from the MCP token |
| `internal/oauth` | Login of apps like Claude and their tokens |
| `internal/mcpserver` | MCP tools, authorization |
| `internal/xiaomitest`, `internal/huaweitest`, `cmd/fakecloud` | Artificial clouds for tests and measurements |

## A sync

A sync covers all accounts of a person at the vendors, one after the other. Names of streams and sources of additional accounts carry the ID of the account.

1. **Lock.** A mutex and a file lock prevent a second sync, also from another process such as `pulsarium sync`. The shortest time between two syncs is checked in the database, so it survives restarts.
2. **Fetch.** Every kind of data is a *stream* with its own mark: "complete until". The sync starts a few days before the mark, asks in chunks of 7 days and moves the mark after storing. The mark never moves back.
3. **Store.** Rows are written only if they changed, in few transactions. A corrected night replaces every night of the same device that it overlaps, because a correction can change its start.
4. **Go back.** At the first sync, the last 7 days come first. When all accounts have them, everything older follows, the newest first, in chunks of up to 28 days. The steps of an account show where its data begins: 2 years without any end the search. All other streams follow them and only look 4 weeks further. The table `history` remembers how far each stream came, so this happens once. A refusal only counts as the end of the data if the cloud still delivers new values. The search ends after 10 minutes, when somebody wants to change the accounts, or after errors, and the next sync goes on. It never turns a complete sync into a failed one, unless the login is refused.
5. **Finish.** The write-ahead log is emptied. After the weekly sync a backup follows.

Scales in Xiaomi Home follow at the end. They need a second session, but the same passToken. A scale can be registered in any region, and each has its own servers. The search through all of them runs at the first sync, once a week and when somebody asks for a sync. Other syncs only ask the scales that are known. No problem there ends a sync or stops the account.

What an error means:

| Error | Consequence |
|---|---|
| Network, HTTP 429 or 5xx | Up to 4 attempts with growing pauses. Then the sync ends as `failed` and the next one repeats the rest. |
| Refusal of one stream | Reason in `status`. The others go on. `partial` if the stream is a core one. Optional streams that never worked are tried once a week. |
| Expired session | One new login per sync. |
| Refused login | All syncs stop until the passToken changes or `resume` is called. Restarts do not change that. |
| Stop or power cut | Finished streams stay, the overlap repeats the rest. |

## An upload

The app posts JSON to `/upload`, in the format of the app HC Webhook, which also works. Its records are translated to the metrics of the Xiaomi cloud, so that all tools work for both. The upload is stored completely before the answer, otherwise the app repeats it. Repeated records replace themselves. A test, which checks address and key, stores nothing.

The app sends the last 30 days once. After that, Health Connect tells it what has changed, also if a watch delivers late. Everything older follows in steps of 30 days back to the first record, if the user allows access to past data. Health Connect limits how much an app may read, so the app remembers how far it came. It remembers the new position only after the service has stored the values. Steps, calories, water and all else that adds up go as totals of the days that have changed, in which Health Connect counts phone and watch once. Android decides when the hourly job runs.

## Several people

`people.json` lists the members with a name, an ID and a random secret. The owner's data is directly in `DATA_DIR`, that of everybody else in `people/<id>`. The token decides whose data a request is about. Syncs of different people and uploads run one after another, which limits the memory. While a sync goes back in time, it lets others go first.

## Decisions

**A database per person.** No query can mix up people by mistake, because it only knows one of them. Removing a person means deleting a directory. The price is a few connections more, whose caches are small and closed after five minutes.

**Notes instead of precalculated analyses.** What a week means is decided by the assistant, not by this service. It can save its result, and later answers contain it. A result from before the end of its period is marked as incomplete.

**A compiled web interface.** [Svelte](https://svelte.dev) turns the pages into about 40 KB of compressed script without a runtime library. Node.js is only needed for the build, the files are part of the binary. The icons come from [Lucide](https://lucide.dev) and [Simple Icons](https://simpleicons.org).

**Xiaomi's own login page.** The service asks Xiaomi for a login page, the user logs in there, and Xiaomi hands the token to the waiting service. Nobody has to copy cookies, and the service never handles a password.

**No official interface of Huawei.** It gives private developers little more than steps, and Huawei Health does not write to Health Connect. The service therefore uses the interface of that app itself.

**The login at Huawei in the app.** The cloud of the app Huawei Health also answers its own login, which ends at an address that only an app can open. The app opens the login page and catches that address. It passes the code to `/upload/huawei` with the key of the phone and keeps nothing. The service exchanges the code for tokens and renews them itself, so that no phone has to be on. The code works once, so the service waits for a running sync before it uses it.

**The phone instead of one interface per vendor.** Oura, WHOOP, Withings, Polar and Google offer official interfaces, but each user would have to register an application with each vendor. Garmin's is for companies, and the unofficial one breaks often. Health Connect already collects the data of nearly all of them on the phone, and one app forwards it.

**An own app.** The existing one costs money in the Play Store and needs its own scanner. The service delivers its app itself, in the same version, so a user only needs the page that the QR code opens. The app has no scanner and no settings. A link from the page connects it, but any website can open such a link, so the app shows the address and asks first.

**All keys are derived from one secret** with HMAC, those of other people also from their own. It is the MCP token or random, and a file keeps it, so that the token can be removed later. The key for uploads cannot read data. It only tells the app which vendors are connected, whether that works and when data last came. Sessions of the web interface end with the browser, at the latest after a day, or after 90 days for users who want to stay logged in. The links for a watch are signed and expire after 15 minutes. A new secret invalidates everything.

**A known password only without data.** `admin` and `changeme` make the start simple. They stop working as soon as a password is set or anything is stored, so they cannot open health data. A start password never leads to a session, only to the question for a new password.

**Days are local days.** They have 23 to 25 hours. Aggregates per day use the real start of each day, not multiples of 24 hours. A night belongs to the day of waking up. A daily total of the phone keeps the date that the phone had, also abroad. If a record carries its own time zone, that one counts.

**Absent is not 0.** A band reports 0 when it could not measure a heart rate, SpO2, stress, VO2max or weight. These values are dropped. 0 steps are a value.

**Sources stay apart.** Band and phone can count the same steps. The service does not guess which one is right.

**Only the owner of the account is taken from a scale.** Several people use the same scale, and Xiaomi Home delivers all of them. Weights of another person among the own ones would be worse than none.

**Raw records are kept** for sleep, workouts and daily reports, because the format is undocumented. Samples are only kept as numbers. Fields that could not be stored are listed in `status`.

**SQLite settings.** WAL lets clients read during a sync. With `synchronous=NORMAL` a power cut can undo the last sync but not damage the file. Samples are in a table `WITHOUT ROWID` with the key (metric, time, source): the key is the only index that the queries need.

**Aggregates per day run one query per day.** That is about twice as fast as `GROUP BY`, which sorts all rows. Precalculated days would be faster still for whole years, but need code to keep them correct.

**The server is stateless.** Each MCP request stands alone, so abandoned clients leave nothing behind. `sync_now` waits 25 seconds and then answers that the sync goes on.

**Answers are compact JSON text.** Tables have one list of column names instead of a name per value, which saves tokens. A typed output would be sent twice.

**An own small OAuth server.** Clients like Claude find it through the answer 401, register themselves and open the page for the login. An external one would be another service to run. It only supports what the specification of MCP needs: public clients with PKCE, one hour of access, renewal with rotating tokens. IDs of clients and all tokens are signed instead of stored, so nobody can fill the disk without a login. The database only knows which apps have access and how often they renewed it. Client ID metadata documents are not supported, because the service would have to open addresses that strangers choose.
