<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/banner-dark.svg">
    <img src="docs/images/banner-light.svg" alt="Pulsarium: your health data, on your server, for your AI assistant" width="620">
  </picture>
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-f04a3a" alt="License: MIT"></a>
  <a href="https://modelcontextprotocol.io"><img src="https://img.shields.io/badge/MCP-server-f04a3a" alt="MCP server"></a>
  <img src="https://img.shields.io/badge/Docker-amd64%20%7C%20arm64-2496ed?logo=docker&amp;logoColor=white" alt="Docker for amd64 and arm64">
  <img src="https://img.shields.io/badge/Go-00add8?logo=go&amp;logoColor=white" alt="Written in Go">
  <img src="https://img.shields.io/badge/Android-9%2B-3ddc84?logo=android&amp;logoColor=white" alt="App for Android 9 or later">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="docs/devices.md">Devices</a> ·
  <a href="docs/operation.md">Configuration</a> ·
  <a href="docs/architecture.md">Architecture</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="docs/deployment-truenas.de.md">Anleitung auf Deutsch</a>
</p>

Pulsarium collects the data of smartwatches, fitness trackers, scales, blood pressure monitors and other health devices in a small database on your own server. Claude and other AI assistants can then answer questions about it over the [Model Context Protocol](https://modelcontextprotocol.io).

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/screens-dark.png">
    <img src="docs/images/screens-light.png" alt="The web interface on a phone: connected devices, the steps to connect a Garmin watch, and the access for Claude" width="820">
  </picture>
</p>

## Just ask

> *"How did I sleep this week compared with last week?"*
>
> *"Has my resting heart rate changed since I started running?"*
>
> *"I have had a fever since 14:30, please remember that."*
>
> *"Connect my device."*

## Why Pulsarium

| | |
|---|---|
| 🏠 **Yours** | Everything is stored on your own server. No account with us, no telemetry. Your assistant only gets what it asks for. |
| ⌚ **All brands in one place** | Any device that writes to Health Connect, plus the clouds of Xiaomi and Huawei. |
| 👨‍👩‍👧 **For the whole family** | Everybody has an own login, own devices and an own database. |
| 📱 **Simple** | Choose the brand, follow the steps. In English and German, light and dark. |
| 🎯 **Honest** | Absent values stay absent instead of becoming 0. Every answer states how old the data is. |
| 🪶 **Light** | Less than 30 MB of RAM. Between syncs it sleeps, so hard disks can do so, too. |
| 🔒 **Locked down** | An image without a shell, a non-root user and a read-only file system. |
| 💾 **Backed up** | A backup every week, checked after writing. |

## How it works

```mermaid
flowchart LR
  watch["⌚ Garmin, Samsung, Fitbit,<br>Polar, Oura, Withings …"] --> hc["📱 Health Connect<br>and the Pulsarium app"]
  xiaomi["☁️ Xiaomi cloud"] --> p
  huawei["☁️ Huawei cloud"] --> p
  hc --> p["<b>Pulsarium</b><br>on your server"]
  p <--> ai["💬 Claude and other<br>AI assistants"]
```

| | Through the phone | Through the cloud of the vendor |
|---|---|---|
| **Devices** | All that write to Health Connect on Android 9 or later | Xiaomi with Mi Fitness, scales also with Xiaomi Home. Huawei with Huawei Health. |
| **Setup** | A few taps on the phone | Log in at the vendor |
| **Data** | What the vendor's app shares, often without its own scores | Xiaomi: more detail, for example stress and vitality. Huawei: values per day, single heart rates, nights and workouts. |

> [!IMPORTANT]
> Pulsarium is young. **Compare the values with the app of your device for several days before you trust them.** It is unofficial and not affiliated with any vendor. The interfaces of the clouds are undocumented and can change or stop at any time.

<details>
<summary><b>What has been tested so far</b></summary>

| | State |
|---|---|
| Xiaomi cloud | Works with a real account. The values are still being compared with the app. |
| Huawei cloud | The login works with a real account. The values are not compared yet. |
| Scales in Xiaomi Home | Measurements of a real scale arrive. The values are not compared yet. |
| App for Android with Health Connect | Tested with artificial data only |
| iPhone | Not tested |

</details>

## Quick start

You need Docker with Compose, and a reverse proxy with TLS if assistants or phones connect over the internet.

**1. Start the service** with [`compose.yaml`](compose.yaml) and [`.env.example`](.env.example):

```sh
mkdir data && sudo chown 568:568 data && sudo chmod 700 data
cp .env.example .env && chmod 600 .env
docker compose up -d
```

**2. Log in.** Open the address of the service in a browser. The first login is `admin` with the password `changeme`, or your `MCP_TOKEN` if you set one. You then choose your own name and password, and `admin` no longer exists.

> [!WARNING]
> Do this right after the start. Until then, everybody who reaches the service can do it.

**3. Connect a device.** Choose its brand, the page shows every step. The first sync fetches the last days and then goes back in time as far as there is data. [More about devices](docs/devices.md)

**4. Connect your assistant** with the address `https://your-domain/mcp`. In Claude, add it as a custom connector. A page of the service opens, where you allow the access.

## For your assistant

Clients with OAuth, like Claude, need nothing but the address. The web interface lists all apps with access and can disconnect them. Clients without OAuth send the header `Authorization: Bearer <token>`: `MCP_TOKEN` for the owner, for everybody else the token that the owner finds under **Edit user**. Always use TLS, otherwise tokens cross the network in plain text.

<details>
<summary><b>All tools</b></summary>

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

</details>

Notes keep what happened and what an analysis found, so that an assistant does not have to load and work out everything again.

## Family

Choose **Add a user** in the web interface and send them the address, their name and the start password. At the first login they choose their own password, then they connect their devices and their assistant.

- The user of the first login is the owner. The owner sees and manages everybody, and can ask: *"How did Anna sleep?"*
- Everybody else sees only their own data.
- Removing a person deletes all their data and ends their access at once.
- Up to 10 people are possible.

## More

| | |
|---|---|
| [Connecting devices](docs/devices.md) | Phone, Xiaomi and Huawei in detail, and the limits |
| [Configuration and operation](docs/operation.md) | All settings and commands, restoring a backup, updates |
| [TrueNAS SCALE](docs/deployment-truenas.de.md) | Step by step, in German |
| [Architecture](docs/architecture.md) | The structure and the decisions behind it |
| [Measurements](bench/README.md) | Computing time, memory and size of the answers |
| [Contributing](CONTRIBUTING.md) | Building, testing and releasing |
| [Security](SECURITY.md) | How to report a vulnerability |

## License

[MIT](LICENSE). Developed by [arthurforster](https://github.com/arthurforster) with [Claude Code](https://claude.com/claude-code). The knowledge about the protocol comes from other projects, see [NOTICE.md](NOTICE.md). The names and logos of the brands belong to their owners.
