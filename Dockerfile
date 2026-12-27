FROM --platform=$BUILDPLATFORM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
# No package needs its install scripts.
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY web ./
RUN npm run check && npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
COPY --from=web /src/internal/web/dist ./internal/web/dist
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/pulsarium ./cmd/pulsarium && \
    cp LICENSE NOTICE.md /out/

FROM scratch
ARG VERSION=dev REVISION=unknown
LABEL org.opencontainers.image.title="pulsarium" \
      org.opencontainers.image.description="Collects the data of health devices in SQLite and serves it over MCP" \
      org.opencontainers.image.source="https://github.com/arthurforster/pulsarium" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /
USER 568:568
# With this limit the runtime returns memory early and stays far below the
# limit of the container.
ENV GOMEMLIMIT=64MiB DATA_DIR=/data
EXPOSE 8080
ENTRYPOINT ["/pulsarium"]
