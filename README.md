# stupid-bot

A stupid user-installable Discord bot with a bunch of random commands.

## Features

- `/ping` — replies with pong
- `/helo` — replies with helo cat
- `/translate` & `Translate` message command — translates text via Google Translate
- `/counter` — posts a button which counts how often it was clicked
- `/note`, `/notes create|delete|list|search` & `Create Note`/`Notes` user & message commands — stores and sends notes
- `/server-features` — lists the features of the current server

## Development

Requires Go 1.26+, Node 24+, [sqlc](https://docs.sqlc.dev/), and Postgres.

```bash
cp example.config.toml config.toml
# edit config.toml

docker compose up -d db
go run . -config config.toml
```

The website is a [Nuxt](https://nuxt.com/) app in `frontend`, which gets embedded into the binary:

```bash
cd frontend
npm ci
npm run embed # builds the website into dist/, which go build embeds
npm run dev   # or: a dev server on :3000 which forwards /api to the bot on :8080
```

Build the bot with `-tags dev` to leave the website out.

## Layout

- `main.go` — loads the config and starts the bot
- `bot` — the Discord client and the website's API, with the slash commands in `bot/commands`
- `frontend` — the website, embedded into the binary
- `internal` — config, logging, version, database (migrations, queries and `dbsqlc`), issues and translate

After changing SQL migrations or queries:

```bash
sqlc generate
```

Local stack with the bot:

```bash
docker compose up -d --build
```

## License

Apache License 2.0 — see [LICENSE](LICENSE).
