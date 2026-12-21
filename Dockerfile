# The website is arch-independent, so build it once on the runner.
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /app

COPY frontend/package.json frontend/package-lock.json ./

RUN --mount=type=cache,target=/root/.npm \
    npm ci

COPY frontend/ ./

RUN npx nuxt generate


FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build

WORKDIR /build

COPY go.mod go.sum ./

RUN go mod download

COPY . .
COPY --from=frontend /app/.output/public ./frontend/dist

ARG TARGETOS
ARG TARGETARCH
# Which build this is, embedded into the binary, see internal/version.
ARG VERSION=dev
ARG COMMIT=unknown

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -trimpath -buildvcs=false \
      -ldflags "-s -w -X github.com/topi314/stupid-bot/internal/version.Version=$VERSION -X github.com/topi314/stupid-bot/internal/version.Commit=$COMMIT" \
      -o stupid-bot .


# Certificates are the same everywhere too, and without a RUN in the last stage no other CPU has to be emulated.
FROM --platform=$BUILDPLATFORM alpine AS certs

RUN apk add --no-cache ca-certificates


FROM alpine

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /build/stupid-bot /bin/stupid-bot

ENTRYPOINT ["/bin/stupid-bot"]

CMD ["-config", "/var/lib/config.toml"]
