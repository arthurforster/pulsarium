# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), versions follow [Semantic Versioning](https://semver.org).

## [Unreleased]

## [0.5.2] - 2027-01-01

### Added

- Scales in a home that somebody else shares in Xiaomi Home. Everybody connects their own account and gets their own measurements. Not yet confirmed with a real account.

## [0.5.1] - 2026-12-28

### Added

- More values from Health Connect: floors, elevation gained, water, nutrition, mindfulness, wheelchair pushes and height. Workouts also get calories, steps, elevation gained, maximum speed, power and cadence. This needs the new version of the app. If it is already connected, tap **Change access** there and allow the new kinds of data.
- Huawei: single values of the heart rate variability, and floors per day.
- `daily_overview` and `summary` show floors, also those of Xiaomi.

### Fixed

- After 5 wrong passwords, only this user has to wait 15 minutes. Before, this locked out everybody at the same internet connection.
- `newest_data` also considers sleep and workouts. It looked too old when only a night had arrived.
- After a change of the watch, `summary` left out metrics as long as the old watch had more days. Now the days of the period decide.
- While older data was fetched, the first part of a night could replace the complete one.
- On journeys to other time zones, daily totals of the phone could count for the wrong day or twice. This needs the new version of the app.

### Changed

- A new README with pictures. Details about devices and the operation moved to [docs](docs).

## [0.5.0] - 2026-12-27

The project is now called **Pulsarium**, because it has long been about more than Mi Fitness. To update from an older version:

1. Write a backup.
2. In the YAML, change the image to `ghcr.io/arthurforster/pulsarium` and the first word of the health check to `/pulsarium`. This is also the name of the command in the container. The directory and the name of the container can stay.
3. Log in to the web interface again. Keys, passwords and connections with AI assistants stay valid.
4. Android sees the app as a new one. Remove the old app, load the new one from the web interface and connect it again.

The first start renames the database and the backups. To go back to an older version, stop the service and rename `pulsarium.db*` to `mi-fitness.db*` first.

### Added

- After the last days, the first sync fetches everything older that the cloud still has. Accounts that are already connected get it with the next sync. `status` says as long as something is missing.
- The app sends everything that Health Connect has, not only the last 30 days. Phones that are already connected must allow access to past data under **Change access**.
- The app shows what is connected and when data last arrived, also for Huawei. It learns nothing else from the service. After a login at Huawei with an older version, log in once more to see it.

### Changed

- `INITIAL_DAYS` is now the limit for older data. The default is 3650 days instead of 7.
- The app no longer sends people to a computer: the web interface on the same phone is enough.

## [0.4.0] - 2026-12-26

### Added

- **Stay logged in** at the login: 90 days. Without it, the login ends with the browser, at the latest after a day.
- An own app for Android, which the service offers for download. It reads Health Connect and sends new values about every hour, the first time those of the last 30 days.
- Huawei: log in once with the app, then the service fetches steps, calories, sleep, heart rate, stress, workouts and weight itself. Not tested with a real account yet.

### Changed

- The QR code opens the next steps on the phone with its normal camera. It no longer works in HC Webhook. Phones that are already connected keep working, and other apps can still be set up by hand.
- The web interface only names devices with data of the last 7 days, and scales. Several devices are one line, which shows their names after a tap.
- The token of a member moved from the start page to **Edit user**. Only programs without OAuth need it.
- The field `xiaomi_login` of `status` is now called `cloud_login`.

## [0.3.1] - 2026-12-25

### Added

- `MCP_TOKEN` can be removed after one start with this version. It then no longer gives access, but the keys stay valid.

## [0.3.0] - 2026-12-25

There is no image of this version, use 0.3.1.

### Added

- Users with name and password. The first login with `admin` asks for the real name and password, after that `admin` no longer exists. The owner adds users, who get a start password and choose their own at the first login.
- `MCP_TOKEN` is optional for new installations. The first login is then `admin` with `changeme`, as long as there is no data.
- Command `password` for an owner who forgot theirs.
- Login with OAuth: clients like Claude only need the address. The user logs in in the browser and allows the access. The web interface lists these apps and can disconnect them. Tokens in the header still work.

### Changed

- The web interface no longer accepts tokens, except `MCP_TOKEN` at the first login. Existing sessions end.
- Start passwords replace the links for invitations. People from version 0.2.0 need one.

## [0.2.0] - 2026-12-25

### Added

- Scales in the app Xiaomi Home, found with the same login in every region.
- Blood glucose, body temperature, water, bone and lean mass and basal metabolism from phones. Any health device whose app writes to Health Connect can be connected.
- Several people with own data, own keys and an own page. The owner invites them with a link.
- Several Xiaomi accounts per person, also of different regions.
- Tool `summary`, which compares a period with the time before in about 1,000 characters.
- Notes about days and periods with the tools `notes`, `save_note` and `delete_note`. `summary` and `daily_overview` contain them.
- Web interface at the address of the service. It connects watches and the Xiaomi account and shows when data arrived last. Log in with `MCP_TOKEN`.
- Login on the page of Xiaomi instead of copying cookies. The settings in `.env` still work.
- Steps for Huawei watches, with the app Health Sync.
- Data of any device that writes to Health Connect on Android, uploaded by the app HC Webhook. The new tool `connect_device` returns a link to a page with a QR code that sets it up.
- Metrics `hrv`, `respiratory_rate`, `skin_temperature`, `body_fat` and blood pressure.
- `data_status` shows the last upload of a phone.

### Changed

- Body values of scales in Mi Fitness have the same names as those of other devices, for example `body_fat` instead of `weight.body_fat_rate`.
- `daily_overview` returns 7 instead of 31 days by default.
- The Xiaomi account is optional. The field `login` of `status` is now called `xiaomi_login`.
- `status` always contains `stream_problems` and `fields_not_stored`. Empty means that there are none.

### Fixed

- A sync blocked other writes while it waited for the cloud.
- The sleep score of the daily report was missing, because the report has a source of its own.

## [0.1.1] - 2026-12-25

### Added

- Image tag `latest`, which points to the newest release.

## [0.1.0] - 2026-12-25

### Added

- Incremental sync of heart rate, sleep, steps, calories, SpO2, stress, workouts and more from the Mi Fitness cloud, on a schedule or on request.
- Storage in SQLite with weekly, verified backups.
- MCP server with the tools `status`, `daily_overview`, `timeseries`, `sleep`, `workouts` and `sync_now`.
- Container image for amd64 and arm64 with SBOM and build provenance.
