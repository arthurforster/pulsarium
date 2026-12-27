# Pulsarium

A small service that collects the data of health devices in a local SQLite database and serves it to AI assistants over the [Model Context Protocol](https://modelcontextprotocol.io): smartwatches, fitness trackers, scales, blood pressure monitors, glucose meters, thermometers and more.

There are two ways in, alone or together:

| | Phone | Cloud of the vendor |
|---|---|---|
| Devices | All that write to Health Connect on Android 9 or later, for example Garmin, Samsung, Fitbit, Polar, Oura, Withings | Xiaomi with Mi Fitness, scales also with Xiaomi Home. Huawei with Huawei Health. |
| Setup | A few taps on the phone | Log in at the vendor |
| Data | What the vendor's app shares, often without its own scores | Xiaomi: more detail, for example stress and vitality. Huawei: values per day, single heart rates, nights and workouts. |

Unofficial, not affiliated with any vendor. The interfaces of the clouds are undocumented and can change or stop at any time.

> **Status:** the Xiaomi cloud works with a real account, but the values are still being compared with the app. The app for Android and the end of the login on the page of Xiaomi are tested with artificial data only. The login at Huawei works with a real account, its values are not compared yet. The iPhone and scales in Xiaomi Home are not tested with real accounts or devices at all. Compare the values with the app for several days before you trust them.

*Deutsch: [Anleitung für TrueNAS SCALE](docs/deployment-truenas.de.md)*

## Features

- **For the whole family:** everybody has an own page, own devices and an own database. Several accounts per person are possible, also of different vendors and regions.
- **Short answers:** `summary` describes a week in about 1,000 characters. Notes keep what happened and what an analysis found, so that an assistant does not have to load and work out everything again.
- **Web interface** to connect devices and accounts, without a shell or configuration files.
- **Incremental syncs** with the Xiaomi cloud at fixed times with a small overlap, so that corrections and late uploads are found. A weekly sync looks back 30 days.
- **Quiet in between:** the process sleeps, writes nothing and needs less than 30 MB of RAM.
- **Honest data:** absent values stay absent instead of becoming 0, devices are kept apart, and every answer states how old the data is.
- **Careful with the account:** few requests, limited retries, and a full stop when the vendor refuses the login.
- **Locked down:** an image without a shell, a non-root user, a read-only file system, and requests to hosts of Xiaomi and Huawei only.
- **Weekly backups** that are checked after writing.

## Quick start

You need Docker with Compose, and a reverse proxy with TLS if clients or phones connect over the internet.

```sh
mkdir data && sudo chown 568:568 data && sudo chmod 700 data
cp .env.example .env && chmod 600 .env
docker compose up -d
docker compose logs
```

Open the address of the service in a browser and log in with the name `admin` and the password `changeme`. You then choose your own name and password, and `admin` no longer exists. Do this right after the start: until then, everybody who reaches the service can do it. If you set `MCP_TOKEN`, it replaces `changeme`.

Choose the brand of your device. The page shows every step. Then [connect a client](#connect-a-client).

### Any device, through the phone

1. Turn on Health Connect in the app of the device.
2. Open the web interface on the phone and choose the brand. On a computer it shows a QR code for the camera of the phone instead. The page offers the app of this service for download.
3. Tap **Connect with the app** there, confirm the address and allow the access to Health Connect.

Your assistant can also give you a link to these steps, valid for 15 minutes: **"Connect my device."**

The app then sends new values about every hour, if you allow the access in the background. Otherwise it does so whenever you open it. It asks only for the kinds of data that this service stores. Steps, distance and calories arrive as totals per day, in which Health Connect counts steps of phone and watch once. The app needs an address with `https`.

On an iPhone, the app Health Webhook can send the values. The page shows what to enter there.

### Xiaomi, through the cloud

Choose Xiaomi in the web interface and log in on the page of Xiaomi. The service never sees your password. It keeps the login token in the directory `data`, readable for the service only.

Everybody can connect several accounts, also of different regions. Bands and watches arrive as far as the app Mi Fitness shows them.

**Scales in Xiaomi Home** are found with the same login in every region, for example a scale from China next to a watch in Europe. Only measurements of the account's owner are stored, not those of other people on the same scale or those that nobody has claimed in the app. Not every model shares its data: `status` says so. Devices that are only in Zepp Life do not appear.

Alternatively enter the token there or in `.env` as `MI_USER_ID` and `MI_PASS_TOKEN`. This is the first account of the owner. A new value there replaces what the web interface saved for it. Both values are cookies: sign in at <https://account.xiaomi.com>, open the developer tools of the browser and copy `userId` and `passToken` of `account.xiaomi.com`. **The passToken is as valuable as your password.** Never post it anywhere.

The first sync starts by itself. It fetches the last 7 days and then goes back in time until the cloud has nothing older. With several years of data this can take more than one sync. An interruption loses nothing, and `status` says as long as something is missing. `INITIAL_DAYS` limits how far it goes back.

To fetch a timespan again, for example after a correction in the cloud: `docker compose exec pulsarium /pulsarium sync -days 90`.

New values only appear after the app on your phone has synced with the band.

### Huawei, through the cloud

1. Open the web interface on an Android phone and choose Huawei. On a computer it shows a QR code for the camera of the phone instead. The page offers the app of this service for download.
2. Tap **Connect with the app** there and log in on the page of Huawei. Tick **Select all** and tap **Allow**.

The app only does this login, because it ends at an address that no browser can open. It passes a code that works once to the service, which then fetches the data itself. The app is not needed after that. Huawei ends the access after about 180 days, then log in again the same way.

If the login fails, **Copy report** in the app helps to find the reason. As an alternative, the app [Health Sync](https://play.google.com/store/apps/details?id=nl.appyhapps.healthsync) of another vendor can copy from Huawei Health to Health Connect. It costs money after a trial. Then choose **Other** instead of Huawei.

### Family

Choose **Add a user** in the web interface and send them the address, their name and the start password. At the first login they choose their own password, then they connect their devices and their assistant.

- The user of the first login is the owner. The owner sees and manages everybody, and can ask: "How did Anna sleep?"
- Everybody else sees only their own data.
- Removing a person deletes all their data and ends their access at once.
- Up to 10 people are possible.

## Connect a client

The endpoint is `https://your-domain/mcp` (Streamable HTTP).

- **Claude and other clients with OAuth** need nothing but this address. A page of the service opens, where you log in once and allow the access. The web interface lists all apps with access and can disconnect them.
- **Clients without OAuth** send the header `Authorization: Bearer <token>`: `MCP_TOKEN` for the owner, for everybody else the token that the owner finds under **Edit user**.

Use a TLS proxy. Without it, tokens cross the network in plain text.

| Tool | Purpose |
|---|---|
| `status` | State of login and syncs, available metrics, problems |
| `summary` | A period compared with the time before, unusual days, notes. The best start. |
| `daily_overview` | Main values of each day |
| `timeseries` | One metric: single values, or per 5 min, 15 min, hour, day, week or month |
| `sleep` | Nights and naps, with `details` including the course of the stages |
| `workouts` | Workouts, with `details` including all fields |
| `notes` | Events and earlier analyses, by time or text |
| `save_note`, `delete_note` | Remember an event ("fever since 14:30") or the result of an analysis |
| `connect_device` | Link to connect a device through the phone |
| `sync_now` | Sync with the clouds now, at most every 15 minutes |

Only `sync_now` contacts the clouds. All other tools use the local database, and none can change health data. As soon as there are several people, the owner's tools have the parameter `person`.

## Configuration

All settings are environment variables.

| Variable | Default | Meaning |
|---|---|---|
| `MI_USER_ID`, `MI_PASS_TOKEN` | | Login for the Xiaomi cloud, optional |
| `MI_REGION` | `de` | Data center: `de`, `cn`, `ru`, `i2`, `sg` or `us` |
| `MCP_TOKEN` | | Token of the owner for clients without OAuth and password for the first login, at least 32 characters (`openssl rand -hex 32`). Required for the first start with `MI_PASS_TOKEN`. It can be removed after the first start, a different one ends all connections. |
| `TZ` | `Europe/Berlin` | Zone that defines a day |
| `SYNC_TIMES` | `07:30,13:00,18:00,22:30` | Local times, `off` disables them. Up to 3 random minutes are added. |
| `INITIAL_DAYS` | `3650` | How many days to go back for older data, at most 3650 |
| `OVERLAP_DAYS` | `3` | Days to fetch again at every sync |
| `DEEP_DAYS` | `30` | Days to fetch again once a week |
| `MIN_SYNC_MINUTES` | `15` | Shortest time between two syncs |
| `BACKUP_KEEP` | `4` | Number of weekly backups, `0` disables them |
| `LISTEN` | `:8080` | Address of the HTTP server |
| `DATA_DIR` | `/data` | Directory of the databases, the backups and the login tokens |

## Operation

| Command | Purpose |
|---|---|
| `pulsarium serve` | Run the service (default) |
| `pulsarium sync [-days N]` | Sync everybody once, optionally fetch N days again (at most 365) |
| `pulsarium backup` | Write a backup of everybody now |
| `pulsarium verify FILE` | Check a backup |
| `pulsarium password` | Give the owner a new start password, if it was forgotten |
| `pulsarium resume` | Allow syncs again after a refused login |
| `pulsarium healthcheck` | Ask the running service for its health |
| `pulsarium version` | Print the version |

**Expired login:** the service stops asking the vendor and says so in the log and in `status`. Log in again in the web interface. For the Xiaomi account of the configuration you can also put a new passToken into `.env` and recreate the container. `docker restart` does not read `.env` again.

**Restore:** the owner's files are in `data`, those of others in `data/people/<id>`. `data/people.json` holds the names and `data/secret` the source of all keys. Neither is part of a backup. Stop the service, move `pulsarium.db*` away, copy a file from `data/backup` to `data/pulsarium.db`, make it readable for the service only (owner 568, mode 600), and start again. Never copy the live database file: recent changes can still be in its `-wal` file.

**Update:** write a backup, change the version of the image, recreate the container. See [CHANGELOG.md](CHANGELOG.md).

## Limits

- It is unknown which values the clouds deliver for each device and region. `status` lists what arrived, what was refused and which fields are not stored.
- Single values that were deleted in the cloud or on the phone stay in the local database.
- How far back the clouds keep data is unknown. A phone delivers what Health Connect has. Without the permission for past data these are the last 30 days.
- A device that is connected both ways appears as two sources. Do not add them up.
- GPS tracks and the second-by-second course of workouts are not fetched.
- Huawei merges the data of all devices of an account. It delivers steps, calories, resting heart rate and stress per day, and nights without the course of their stages.
- If several people use one scale with the same Huawei account, their weights cannot be told apart.
- The owner, and everyone with `MCP_TOKEN`, can read the health data of all people.

## Development

[docs/architecture.md](docs/architecture.md) explains the structure and the decisions behind it, [CONTRIBUTING.md](CONTRIBUTING.md) how to build, test and release, [bench/README.md](bench/README.md) the measurements. Please report vulnerabilities as described in [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE). The knowledge about the protocol comes from other projects, see [NOTICE.md](NOTICE.md).
