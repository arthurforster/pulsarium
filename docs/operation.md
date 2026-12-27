# Configuration and operation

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

## Commands

Run them in the container, for example `docker compose exec pulsarium /pulsarium backup`.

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

## Expired login

The service stops asking the vendor and says so in the log and in `status`. Log in again in the web interface. For the Xiaomi account of the configuration you can also put a new passToken into `.env` and recreate the container. `docker restart` does not read `.env` again.

## Restore a backup

The owner's files are in `data`, those of others in `data/people/<id>`. `data/people.json` holds the names and `data/secret` the source of all keys. Neither is part of a backup. Stop the service, move `pulsarium.db*` away, copy a file from `data/backup` to `data/pulsarium.db`, make it readable for the service only (owner 568, mode 600), and start again. Never copy the live database file: recent changes can still be in its `-wal` file.

## Update

Write a backup, change the version of the image, recreate the container. See [CHANGELOG.md](../CHANGELOG.md).
