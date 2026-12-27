# Contributing

Bug reports and pull requests are welcome. For larger changes please open an issue first.

**Never post a passToken, an MCP token, a user ID or real health data**, not even in a test.

## Setup

You need Go (the version in `go.mod`), `make` and a C compiler for the race detector. The web interface in `web` needs Node.js 24 or later, but tests and linters work without it. Docker is only needed for the image.

```sh
make check   # linters, tests, known vulnerabilities
make fuzz    # fuzz tests, 20 seconds each, for changes to the parsing
make web     # web interface, needed once before a manual go build
make build   # web interface and static binary ./pulsarium
```

CI runs `make check` and builds the image for pull requests and versions, but not for a push to a branch. A change needs all of it to pass.

The app for Android in `android` needs a JDK 17 or later and the Android SDK, with `ANDROID_HOME` pointing to it.

```sh
make android # tests, linter and app
```

With `ANDROID_KEYSTORE` and `ANDROID_KEYSTORE_PASSWORD` the app is signed with the key `release` of that file and becomes part of the next build of the service, which offers it at `/app.apk`. The file never belongs in the repository.

## Rules

- Code follows [Effective Go](https://go.dev/doc/effective_go), the [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments) and the [Google Go Style Guide](https://google.github.io/styleguide/go/). `.golangci.yml` enforces what a tool can check.
- Every fix and every new behavior comes with a test. Tests use the artificial clouds in `internal/xiaomitest` and `internal/huaweitest` and never contact a vendor.
- An exception for a linter names the linter and gives the reason.
- Comments explain why, not what. Dependencies need a good reason: there are three in Go.
- Optimize only what a measurement shows to matter.
- Describe user-visible changes under *Unreleased* in `CHANGELOG.md`.
- Commit messages have a short imperative summary, then the reason.

## Add a metric

For the phone, add it to `metrics` in `internal/phone/upload.go`. For the Xiaomi cloud, add its key to `streams` in `internal/syncer/streams.go`. For Huawei, add it in `internal/huawei/data.go`. If it deserves a readable name, add that to `aliases` in `internal/query/metrics.go`. If 0 means "not measured", add the field to the list in `internal/health`.

## Release

Versions follow [Semantic Versioning](https://semver.org).

Once per repository, create the key that signs the app. Store the file and its password safely: without them, no installed app can be updated.

```sh
keytool -genkeypair -keystore release.p12 -storetype PKCS12 -alias release -keyalg RSA -keysize 4096 -validity 10000 -dname CN=pulsarium
base64 -w0 release.p12
```

The second output is the secret `ANDROID_KEY` of the repository for GitHub Actions, the password is `ANDROID_KEY_PASSWORD`.

1. In `CHANGELOG.md`, move the entries from *Unreleased* to the new version with its date. Set the version in `compose.yaml`.
2. After the change is merged, push the tag, for example `git tag v0.1.1 && git push origin v0.1.1`.
3. CI checks everything again and publishes `ghcr.io/<owner>/pulsarium:0.1.1` for amd64 and arm64 with an SBOM and build provenance. `latest` moves along, except for pre-releases such as `v1.0.0-rc.1`.
