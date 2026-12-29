FROM --platform=$BUILDPLATFORM docker.io/library/golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
WORKDIR /src
ENV GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY api ./api
COPY internal ./internal
COPY cmd/manager ./cmd/manager
ARG TARGETOS
ARG TARGETARCH
ARG VERSION
ARG GIT_COMMIT
ARG BUILD_DATE
RUN set -eu; \
    test "$TARGETOS" = linux; \
    case "$TARGETARCH" in amd64|arm64) ;; *) exit 1 ;; esac; \
    test "${#VERSION}" -le 64; \
    case "$VERSION" in ""|[!A-Za-z0-9]*|*[!A-Za-z0-9._+-]*) echo "Invalid build version" >&2; exit 1 ;; esac; \
    case "$GIT_COMMIT" in ""|*[!0-9a-f]*) echo "Invalid Git commit" >&2; exit 1 ;; esac; \
    test "${#GIT_COMMIT}" -eq 40 || test "${#GIT_COMMIT}" -eq 64; \
    case "$BUILD_DATE" in ????-??-??T??:??:??Z) ;; *) echo "Invalid build date" >&2; exit 1 ;; esac; \
    case "$BUILD_DATE" in *[!0-9TZ:-]*) exit 1 ;; esac; \
    pkg=github.com/mirzawho/paas-engine/modules/operator/internal/buildinfo; \
    CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -mod=readonly -trimpath -buildvcs=false \
      -ldflags="-s -w -X $pkg.version=$VERSION -X $pkg.gitCommit=$GIT_COMMIT -X $pkg.buildDate=$BUILD_DATE" \
      -o /manager ./cmd/manager

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
ARG VERSION
ARG GIT_COMMIT
ARG BUILD_DATE
LABEL org.opencontainers.image.source="https://github.com/mirzawho/paas-engine" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$GIT_COMMIT" \
      org.opencontainers.image.created="$BUILD_DATE" \
      org.opencontainers.image.licenses="Apache-2.0"
COPY --from=build /manager /manager
USER 65532:65532
ENTRYPOINT ["/manager"]
