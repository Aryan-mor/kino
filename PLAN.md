# Kino plan

## Vision

Kino is one fast, light Go program that turns a private Telegram channel into a media server. You sign
in once, type one address into the app you already use, and press play.

Telegram storage stays the heart of it. Later, other storage backends plug into the same place.

Kino removes what made the earlier setup heavy:

| Before | With Kino |
|---|---|
| A .NET Jellyfin process to download, run and set up | The Jellyfin API is part of the binary |
| A Node.js Seerr process | A request queue in the binary that speaks the Seerr API |
| `.strm` files and library scans | The catalog is the library. A new post shows up within seconds of being indexed |
| A proxy that rewrites HTML and JSON | Every answer is written by Kino itself |
| Separate users in each app | One SQLite file with users, tokens and progress |

Rules that hold in every phase:

- One binary, no CGO, no database server, and nothing downloaded at the first start.
- Files play as they are. There is no transcoder.
- Telegram features are never traded away: the bot pool, block cache, indexing, search, bot inbox,
  mirrors, shared library and subtitles.
- Item ids and watch state survive restarts and edited captions.

## Phase 1: direct-play Jellyfin API (done)

`internal/jfapi` answers the part of the Jellyfin 10.10.7 API that apps need, so Swiftfin, Findroid,
Infuse and Streamyfin can connect to Kino with no Jellyfin installed.

| Part | Package |
|---|---|
| Users, tokens, progress, title details (`DATA_DIR/kino.db`) | `internal/jfapi` |
| Films, series, seasons, episodes, home videos | `internal/jfapi` over `internal/catalog` |
| Byte ranges from cache or Telegram | `internal/gateway`, `internal/blockstore` |
| Subtitles from the channel, the archives and online | `internal/extsubs`, `internal/subtitles`, `internal/subarchive` |
| Running time, tracks and subtitles of new files | `internal/prepare` |
| Titles, posters and backdrops | `internal/tmdb`, cached in `DATA_DIR` |

An external Jellyfin (`JELLYFIN_URL` or `JELLYFIN_MANAGED=true`) and Seerr still work. Neither starts
unless it is asked for.

Left to do before calling phase 1 finished:

- [ ] Try each app against a real library and fix what it asks for beyond the core endpoints.
- [x] Manage users in the desktop app: add, remove, change a password.
- [x] Posters without a key of your own. One is built in, and `TMDB_API_KEY` replaces it.
- [x] Answer the network search of apps (UDP 7359), so nobody has to type an address.
- [x] Quick Connect, approved in the desktop app.
- [x] Skip intro from the named chapters of MKV files. MP4 chapters are not read.
- [x] Read the next episode ahead.
- [x] Encrypted backup of `kino.db` in the library channel, and its restore.
- [x] Send library changes over `/socket`, checked every 30 seconds.
- [x] Archive embedded subtitles without a Jellyfin. Only text tracks, not picture ones.
- [x] Stop writing `.strm` files when no external Jellyfin reads them. The catalog still uses their
      paths as names, and files from before stay where they are.

## Phase 2: requests and the desktop app (done)

Kino answers the part of the Seerr API that players use, on the same address as the media server.
Fladder and Streamyfin take one Kino address twice: as the media server and as the Seerr address. No
Seerr, Node.js or Jellyfin process runs.

### Requests: `internal/seerrapi`

| Part | How it works |
|---|---|
| Sign-in | The users and lockout of phase 1. The session cookie is a `jfapi` token, so signing out ends it |
| Discover, search, details | `internal/tmdb`, marked with what the catalog already has |
| Requests | Rows in `DATA_DIR/kino.db`, one per title. Another season joins the row that is there |
| States | Pending, searching, available, failed. Waiting and declined with approval on |
| Fulfil | `cmd/kino/requests.go` hands a new request to `internal/tgsearch` at once. What it finds enters like any other post |
| Available | Decided by the library alone, whichever way the file got there |
| Desktop API | `/panel/kino-info`, `/panel/requests` and `/panel/discover` |

- Discover and search use the built-in TMDB key, or `TMDB_API_KEY`.
- Without a signed-in Telegram account a request stays pending.
- `/api/v1/` is mounted only when no external Seerr runs. `internal/seerr` and the `/seerr/` proxy
  stay for people who run an external Jellyfin.

### Desktop app: `desktop/`

- The Softkey look: warm neutral surfaces, a coral accent, keys on a 2px edge, light and dark, and
  Vazirmatn for Persian.
- Screens in four groups: General, Telegram storage, Media and automation, System. Settings holds the
  connection, the addresses and the Telegram API. Ctrl K goes to any screen.
- Overview: library, bots, requests and cache, and a **Connect to Kino** card with the addresses, the
  admin user, the password file and steps for Fladder, Swiftfin, Findroid and Infuse.
- Requests: search for a title, request it, filter by state, delete.
- The setup no longer asks about an external Jellyfin or Seerr. Both are still set in `.env`.
- `KINO_SERVICE_URL` picks the service, then `JFTG_SERVICE_URL`, then the saved server, then this
  computer.

### Left to do

- [ ] Try Fladder and Streamyfin against a real library. So far only the tests have called the API.
- [x] Approval, off by default. When on, requests of people who are not administrators wait for one.
- [x] Fill a long series faster. One search pass copies at most three files, and a series that got
      one is searched again on the next pass.
- [ ] Import the open requests and watchlists of an external Seerr, then remove `internal/seerr`, its
      download and the `/seerr/` proxy.

## Phase 3: storage backends, automation, MCP and CLI

### Storage

```go
// internal/storage
type Backend interface {
	Stat(ctx context.Context, key string) (Info, error)
	Open(ctx context.Context, key string, offset, length int64) (io.ReadCloser, error)
	Put(ctx context.Context, key string, r io.Reader, info Info) error
	Delete(ctx context.Context, key string) error
	Walk(ctx context.Context, prefix string, fn func(Info) error) error
}
```

- Telegram is the first backend, made from `tgpool` without changing how it reads.
- `blockstore` becomes middleware. It wraps any backend with the block cache, read-ahead and shared
  reads that Telegram has today.
- Local folders come next, then S3 and WebDAV. The catalog then names a file by backend and key
  instead of by channel and message, with a migration that keeps item ids.

### Automation

Done. See "Events and rules" in `docs/architecture.md`.

Kino publishes events: file added, subtitle missing, playback finished, request approved. Rules match
events and run actions. Rules are data, and new actions are plugins. The first ones replace what is
fixed in code today:

- leave out titles of a country, or below a picture size
- extract embedded subtitles, except in some languages
- find a subtitle, and translate one when none is found

### MCP and CLI

Done. See "MCP server and terminal commands" in `docs/architecture.md`.

- `kino mcp` runs a built-in MCP server with tools to search the library, request a title, read the
  status and manage rules. It uses the same tokens and the same rights as the apps.
- `kino users`, `kino library`, `kino request` and `kino rules` do the same from a terminal.
- Both call the HTTP API of the running service, so there is one implementation of each action.

## Order of work

1. Real apps against phase 1, and the open points above.
2. Fladder and Streamyfin against phase 2, then approval.
3. The `storage.Backend` interface with Telegram behind it, then a second backend to prove it.
4. Events and rules, then MCP and CLI on top of them.
