# stupid-bot

A stupid user-installable Discord bot with a bunch of random commands, and a website for its notes and issues.

## Features

- `/ping` — replies with pong
- `/helo` — replies with helo cat
- `/translate` & `Translate` message command — translates text via Google Translate
- `/counter` — posts a button which counts how often it was clicked
- `/note`, `/notes create|delete|list|search` & `Create Note`/`Notes` user & message commands — stores and sends notes
- `/issues create|list|show|close|reopen|comment`, `create-issue` & `add-to-issue` message commands — a little issue tracker, replies only you can see unless `private: false`
- `/server-features` — lists the features of the current server

Notes, issues and comments made from a message keep its attachments. The bot saves its own copy in `storage.path`, since Discord's links to them expire.

### Website

The bot serves a website on `server.address` (default `:8080`):

- Overview — bot status, stats, open issues and the top `/counter` buttons
- Issues — list, filter, sort, create (with files), edit, close, comment on, share and delete issues
- Notes — list, search, filter by server, channel and user, sort, create, edit and delete notes

Notes and issues show Discord markdown, custom emojis and mentions like Discord does.

It logs in with Discord: set `oauth.client_secret`, `oauth.public_url` and `oauth.allowed_users`, and add `<public_url>/api/discord/callback` as a redirect in the Discord Developer Portal. Logging in also reads the names of your servers, which the bot can't look up itself since it isn't in them. Without `oauth` set up there is no login, and anyone who reaches the website can use it.

An issue can be shared with a link that shows just that issue, its comments and files, without logging in. Anyone with the link can comment on it too.

### MCP server

`<public_url>/mcp` is an [MCP](https://modelcontextprotocol.io/) server, so AI clients like Claude can manage the notes and issues, and read the bot's status and counters. It needs the Discord login: the bot is its own OAuth server for it, so clients find it through `/.well-known/oauth-protected-resource`, register themselves, and send you to log in with Discord and allow them.

- claude.ai: Settings → Connectors → Add custom connector, with `https://stupid.topi.lol/mcp`
- Claude Code: `claude mcp add --transport http stupid-bot https://stupid.topi.lol/mcp`, then log in with `/mcp`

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

After changing SQL migrations or queries:

```bash
sqlc generate
```

Local stack with the bot:

```bash
docker compose up -d --build
```

## Layout

- `main.go` — loads the config and starts the bot
- `bot` — the Discord client and the website's API, with the slash commands in `bot/commands`
- `frontend` — the website, embedded into the binary
- `internal` — config, logging, version, database (migrations, queries and `dbsqlc`), issues and translate

## Deployment

Every push builds `ghcr.io/topi314/stupid-bot` with GitHub Actions. On `master` it then asks Watchtower to update the bot, when the `DEPLOY_URL` and `DEPLOY_TOKEN` secrets are set.

## License

Apache License 2.0 — see [LICENSE](LICENSE).
