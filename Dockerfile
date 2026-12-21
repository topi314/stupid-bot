# The website is arch-independent, so build it once on the runner.
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /app

COPY frontend/package.json frontend/package-lock.json ./

RUN --mount=type=cache,target=/root/.npm \
    npm ci

COPY frontend/ ./

RUN npx nuxt generate


FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build

# Go embeds the version from git into the binary, see internal/version.
RUN apk add --no-cache git

WORKDIR /build

COPY go.mod go.sum ./

RUN go mod download

COPY . .
COPY --from=frontend /app/.output/public ./frontend/dist

ARG TARGETOS
ARG TARGETARCH

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg \
    CGO_ENABLED=0 \
    GOOS=$TARGETOS \
    GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w" -o stupid-bot .


# alpine ships the CA certificates the bot needs for Discord and Google Translate.
FROM alpine

COPY --from=build /build/stupid-bot /bin/stupid-bot

ENTRYPOINT ["/bin/stupid-bot"]

CMD ["-config", "/var/lib/config.toml"]
