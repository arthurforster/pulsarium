# Checks that must pass before a change is merged. CI runs the same targets.
GOLANGCI_LINT := github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
GOVULNCHECK   := golang.org/x/vuln/cmd/govulncheck@v1.11.0
FUZZTIME      ?= 20s
VERSION       ?= dev

.PHONY: web build test lint vuln fuzz check android

# The web interface needs Node.js. Everything else works without it.
web:
	cd web && npm ci --ignore-scripts --no-audit --no-fund && npm run check
	rm -rf internal/web/dist/assets internal/web/dist/index.html
	cd web && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o pulsarium ./cmd/pulsarium

test:
	go test -race -coverpkg=./internal/...,./cmd/pulsarium -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

lint:
	go mod tidy -diff
	go vet -tags bench ./...
	go run $(GOLANGCI_LINT) run ./...

vuln:
	go run $(GOVULNCHECK) ./...

fuzz:
	go test ./internal/health -run '^$$' -fuzz FuzzParse -fuzztime $(FUZZTIME)
	go test ./internal/localtime -run '^$$' -fuzz FuzzParseSchedule -fuzztime $(FUZZTIME)
	go test ./internal/xiaomi -run '^$$' -fuzz FuzzDecodeReply -fuzztime $(FUZZTIME)
	go test ./internal/phone -run '^$$' -fuzz FuzzRecord -fuzztime $(FUZZTIME)

check: lint test vuln

# The app for Android needs its SDK. See CONTRIBUTING.md. The service offers the
# app for download if it is signed.
android:
	cd android && VERSION=$(VERSION) ./gradlew --console=plain testDebugUnitTest lintRelease assembleRelease
	rm -f internal/web/dist/app.apk
	if [ -n "$$ANDROID_KEYSTORE" ]; then cp android/app/build/outputs/apk/release/app-release.apk internal/web/dist/app.apk; fi
