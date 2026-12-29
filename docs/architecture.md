# Architecture

## Components

| Package | Job |
|---|---|
| `internal/tgpool` | One MTProto connection per bot. Schedules every read, benches bots in flood wait |
| `internal/gateway` | HTTP range server. Combines the cache, read-ahead and Telegram reads |
| `internal/storage` | What a place that holds videos can do, with Telegram and local folders as the two backends |
| `internal/localplay` | Keeps the catalog of the local folders that are played from this computer |
| `internal/blockstore` | 1 MiB blocks on disk: an LRU area plus a pinned area |
| `internal/indexer` | Walks channel message ids and keeps the catalog and library current |
| `internal/naming` | Turns a file name and caption into a library path |
| `internal/library` | Writes `.strm`, `movie.nfo` and `poster.jpg` |
| `internal/catalog` | SQLite index of files |
| `internal/jfapi` | The built-in media server. Answers the Jellyfin API from the catalog, with its own users, tokens and progress in SQLite |
| `internal/discovery` | Answers the network search of Jellyfin apps on UDP 7359 |
| `internal/backup` | Copies of `catalog.db` and `kino.db` in the library channel, and their restore on a new computer |
| `internal/extsubs` | Subtitles a player loads beside a video: posted files, archives and online finds, kept on disk and converted between formats |
| `internal/prepare` | Measures new files and finds their subtitles when there is no external Jellyfin |
| `internal/tmdb` | Title, season and picture details from TMDB |
| `internal/jellyfin` | API client and the prober that prepares new items |
| `internal/subtitles` | Identifies tracks from the file head and finds online subtitles |
| `internal/lang` | Language codes, names, scripts, encodings and text detection for any language |
| `internal/managed` | Downloads a pinned Jellyfin build, runs it on loopback, completes its first-run wizard |
| `internal/seerr` | Downloads a pinned Seerr bundle (Seerr and the Node it needs, built in the `seerr-bundles` repository), runs it as a child process and finishes its setup with that Jellyfin as the media server. No Docker |
| `internal/seerrapi` | The built-in request queue: the part of the Seerr API that players use, and the requests of the desktop app |
| `internal/mcpserver`, `internal/cli` | `kino mcp` and the terminal commands. Clients of a running service over `internal/kinoapi` |
| `internal/front` | One port for streams, the settings API, Seerr under `/seerr/`, and the media server: `jfapi`, or a reverse proxy to an external Jellyfin |
| `internal/setup` | API of the first setup. It writes `.env` after checking the bots against the channel |
| `internal/panel` | API of the settings: channel, mirrors, bots, sources, local files, downloads |
| `internal/access` | The code that lets the desktop app in, and the page a browser sees at `/panel` |
| `internal/botinbox` | The private chat with a bot: a person sends a video and its TMDB id, and it is added ahead of the queue |
| `desktop/` | The Electron and React app for the setup and the settings |
| `internal/tguser` | User-account sessions that post a finished download into the channel. Separate from the bot pool |
| `internal/share` | Lets another Telegram account into the library channel, and moves an installation to it. The old account makes the new bots admins, because Telegram refuses that from a new admin |
| `internal/autoupload` | Uploads the local files a person chose, one file per session, and reads each back with a bot |
| `internal/tgsource` | Walks other Telegram channels with a signed-in account and forwards films and series into the library channel server side. Progress and what was copied live in the catalog |
| `internal/newsfeed` | Watches a separate list of channels that post bot links, asks telegram-file-resolver to open each link, and forwards a video that passes the copy rules |

## The desktop app

The service runs by itself and starts at logon. On Windows it makes the task for that when there is none, and
`kino autostart` changes it to start with the computer. The app is only a window to it, so closing or removing
the app changes nothing for people who are watching.

- `desktop/src/main` finds the service. On this computer it asks `/panel/session` for the code, which the
  service gives only to a local program. For a service on another computer the person types the address
  and the code. The main process keeps the code; the window never sees it.
- `desktop/src/renderer` is the window. It asks the main process to call `/panel/...` and `/setup/...`,
  and checks every answer before using it. It cannot reach the network itself.
- `desktop/scripts/mock` is a made-up service for development.

The app and the service are released together with the same version.

## Reading a video

1. A client or ffmpeg requests a byte range from `/s/{token}/{channel}/{message}`.
2. The gateway maps the range to 1 MiB blocks and serves each from disk or Telegram.
3. Concurrent readers of one block share a single Telegram call.
4. After two consecutive blocks, read-ahead fetches the next `GATEWAY_READAHEAD_BLOCKS`.

Each block is scheduled on its own, so one stream can read from every bot at once. This is
how extra bots add speed. Whether Telegram throughput really scales this way must be
measured with `bench`.

A file in the catalog can name a **backend** and a **key** instead of a post. The gateway then reads it from that
backend, without the block cache or read-ahead, at `/s/{token}/0/{number}`. Telegram is read through the same
interface below the cache. Posts keep their channel and message as their name, so their item ids did not change.

### Telegram rules this relies on

- `upload.getFile` reads at most 1 MiB and must stay inside one 1 MiB chunk. The `precise`
  flag permits any 1 KB aligned offset within it.
- File references belong to the account that received them, so each bot looks up each
  message itself and refreshes on `FILE_REFERENCE_EXPIRED`.
- `messages.getHistory` is closed to bots. `channels.getMessages` is open, so the indexer
  walks ids in batches of 100.
- `gotd` follows `FILE_MIGRATE` itself. CDN support is not requested, so Telegram never
  answers with a CDN redirect.

## The built-in media server

`internal/jfapi` reads the catalog into memory every ten seconds and builds films, series, seasons and
episodes from the library paths the indexer chose. Two files of one film become two versions of one item.

- **Ids.** An item id is a keyed hash of the path, so it stays the same after a restart and cannot be
  worked out. Apps load pictures, streams and subtitles without a token, so the id is the permission
  there. A token that is sent must be valid. Everything else needs one.
- **Tokens and passwords.** Only a hash of each token is stored. Passwords use PBKDF2 with a salt.
- **Title details** are read from TMDB in the background and kept in `kino.db`. A page is always drawn
  from memory, so a slow TMDB never slows an app. Pictures are fetched once and kept on disk.
- **Playback** offers the original file only. Its bytes come from the same engine as `/s/`, so cache,
  read-ahead and pinned blocks behave the same.
- **Paths** are matched in lower case, because apps differ in how they write them.
- **Quick Connect** codes live in memory for ten minutes and work once. The app that asks gets a long secret
  beside the short code, and only the secret can be traded for a token.
- **Collections** are drawn for each request, as playlists are, and stay out of the shared snapshot. Those made
  by hand are rows in `kino.db`. Those of TMDB are not stored: the films of the library are grouped by the
  collection in their details, and one shows up with two different films.
- **Media segments** come from the chapters in the header of an MKV file. They are read when a player first
  asks, and kept beside the measurements of that file. A title has to match as a whole.
- **Backup.** `VACUUM INTO` copies the databases while they are in use. The copies are packed into a plain
  `tar.gz`, split into parts of 49 MB when needed. A bot cannot search a channel, so a server that misses a
  database walks the channel by message id, newest first, and stops at the first whole backup. It does this
  before it opens any database, and waits while the channel cannot be read, so that an empty server never
  backs itself up over a good copy. A restored catalog forgets what was measured, because that stayed on the
  old disk.
- **No `.strm` files** are written without an external Jellyfin. Their paths stay the names in the catalog, and
  the catalog tells whether a folder is still in use.

### Videos on this computer

`internal/localplay` scans the folders in `LIBRARY_DIRS` at the start, every ten minutes and after a change of the
list. The files are in a catalog of their own, `local.db`, for one reason: whatever posts to the channel, such as
the subtitle archive, the mirrors and the shared library, reads `catalog.db` and so can never see them. The
backup leaves `local.db` out, because a scan makes it again.

- A key is a hash of the folder and the path inside. A renamed file is a new item, and its watched mark is lost.
- A replaced file keeps its item and is measured again.
- The files of a folder that cannot be read stay in the library, so an unplugged disk does not empty it. The
  same goes for an empty folder, because that is what an unmounted disk leaves on Linux.
- Every read opens the file through `os.Root`, so no link or junction leads out of the folder.
- A film that is in the channel too becomes a second version of the same item.
- Subtitle files beside a video are read at each request and never stored, so no scan has to notice them. A file
  belongs to the video with the longest name it starts with. `Film.2.fa.srt` is for `Film.2.mkv`, not for `Film.mkv`.
- The folders can be changed only from this computer or over Tailscale, at `/panel/library-folders`.

### Events and rules

`internal/events` tells the parts of the service what happened in the others: `file.added`,
`subtitle.missing`, `playback.finished` and `request.approved`. Each is published once, after the change is
saved. Publishing never waits: a subscriber that is 256 events behind misses the next one. Events are not
stored, because the catalog is what remembers open work.

`internal/rules` holds which built-in action is done for which files. **Rules are asked, not run by an
event.** The workers in `prepare` and `subarchive` find open files in the catalog and ask whether a rule
wants them. So a restart in the middle loses nothing, and a file a rule leaves out stays open until a rule
wants it. The event in a rule says at which step the action belongs. `playback.finished` and
`request.approved` have no action yet.

- The rules are one row in `kino.db`, so the backup has them. Without the row, every action is done for every
  file, as before there were rules. An empty list means that nothing is done.
- With an external Jellyfin there is no `kino.db`, and the same workers run without rules.
- A track in a language that is left out is not extracted. A file with no other track counts as done, because
  its post in a shared library has to become ready.
- Filters are not rules. Leaving out a country or a picture size is decided before a file enters the catalog.
- The settings API has `GET`, `POST` and `DELETE /panel/rules`. `POST` replaces the whole list.

### Watching together

`internal/syncplay` is Jellyfin's SyncPlay without HTTP: groups with a queue, a position and the states idle,
waiting, paused and playing. `internal/jfapi/syncplay.go` maps the routes to it.

- A group plays once every member has reported that it is ready. The command to play names a moment that lies
  ahead, twice the slowest ping and at least half a second, so all of them start together. Apps learn how far
  their clock is off from `/GetUtcTime`.
- A report about an entry that is not current any more is answered with the present queue and changes nothing.
  When a video ends, every device asks for the next entry, and only the first one is heard.
- Messages go out over the socket of each device (`internal/jfapi/sockets.go`). Sending never waits. A device
  that lets 128 messages pile up loses its connection.
- A device without a connection leaves its group after 15 seconds, and an empty group is gone. Groups are in
  memory only, so a restart ends them.

### MCP server and terminal commands

Both are clients of the running service. They never open its databases, so there is one place that checks
rights and one process that writes.

- `kino mcp` signs in as a user, with a token from Quick Connect. It calls the Jellyfin API and `/api/v1/` like
  any app, and `/kino/status` and `/kino/rules` for what only administrators may do. Those two are the same
  handlers as under `/panel`, behind `jfapi.Server.ForAdmins` instead of the panel code.
- `kino users`, `library`, `request` and `rules` call `/panel` with the code next to the settings file.
- Both start before the log is opened. `data/kino.log` belongs to the service, and standard output of
  `kino mcp` holds nothing but the protocol.
- A redirect is not followed, so a token cannot reach another server.

The rest of this file about `.strm` files, probing and Jellyfin's caches is about an external Jellyfin.

## Measured Jellyfin behaviour

Measured on Jellyfin 12.4 using a logging range server and synthetic test files. These
results decide the metadata design and should be measured again after a major upgrade.

| Action | Requests to the stream URL | Bytes |
|---|---|---|
| Library scan and rescan | 0 | 0 |
| `POST /Items/{id}/Refresh` with FullRefresh | 0 | 0 |
| Chapter, trickplay and keyframe tasks | 0 | 0 |
| `PlaybackInfo` on an MKV | 1 | 1.25 to 2.25 MiB |
| `PlaybackInfo` on an MP4 with `moov` at the end | 3 | 3.75 MiB |
| Range request through `/Videos/{id}/stream?static=true` | 1 | Exactly the range |

Byte counts are what was written to the socket, an upper bound on what ffprobe consumed.

Other findings:

- `movie.nfo`, `tvshow.nfo`, an episode `.nfo`, `poster.jpg`, `fanart.jpg` and `-thumb.jpg`
  are all honoured next to a `.strm` file. Plain text and Markdown files are not read.
- `<streamdetails>` in an NFO does not fill in streams or runtime. Only a probe does.
- `[tmdbid-N]` in a folder name is enough for full TMDB metadata and images.
- `PlaybackInfo` publishes the raw URL in `Path` with `SupportsDirectPlay: true`, and the web
  client treats remote sources as reachable. The URL must therefore work from clients, not
  only from the server.

## Probing without a player

A library scan does not probe a `.strm` file, so a new item has no runtime, codecs or audio
tracks. The metadata refresh API does not probe either, but `PlaybackInfo` does. So after
each scan the prober calls `PlaybackInfo` once per new file, with no player attached, and
Jellyfin stores the result.

Jellyfin repeats that probe on every later `PlaybackInfo`. To keep it off Telegram, blocks
read during the prober's call are pinned and never evicted. Read-ahead is skipped while a
reader stays inside pinned blocks, because otherwise each repeat probe would look like
sequential playback and fetch extra data.

## Decisions

**`.strm` files, not a virtual drive.** A virtual drive needs FUSE or WinFsp. `.strm` works
the same on Windows and Linux with no kernel driver. The costs are the probe handling above
and the URL being visible to clients.

**`gotd/td`, used directly.** It is pure Go, so the service cross-compiles with CGO off. It
needs no native TDLib build per platform, and `gotgproto` would only add a beta wrapper.

**A private Jellyfin, not a fork.** This is the mode `JELLYFIN_MANAGED=true` turns on. Setup has to be one program and one port. The binary
downloads a pinned official build, listens with it on loopback, and reverse-proxies
everything else. A fork would mean rebuilding Jellyfin on every release. Stream addresses in
API answers are rewritten to the host the client actually used, so the same port works on the
LAN and through a tunnel. Public port mapping stays off.

**Sessions on disk.** Each bot keeps a session in `DATA_DIR/sessions`, so a restart does not
log every bot in again.

**Library paths are stable.** An edited name or caption keeps the existing path, so Jellyfin
keeps the item and its watch state. A replaced document keeps the path and is probed again.

**Mass deletion is refused.** If every known message looks deleted at once, the library is
left alone, since that points at a wrong channel or a Telegram fault.

## Measured on real Telegram

One run against a private channel with 4 bots, 4 videos and 4.4 GiB in total, with Jellyfin
12.4 in Docker on the same machine. Treat these as one sample, since speed depends on the
network and on Telegram.

| Measurement | Result |
|---|---|
| `bench` with 1 bot | 3.2 MB/s |
| `bench` with 4 bots | 11.7 MB/s, including about 5 s before the first block |
| Sustained read through Jellyfin, 4 bots | 16.6 and 19.1 MB/s in two runs |
| First byte at an uncached position | 0.29 and 0.57 s median, worst 1.05 s |
| Reading 4 MiB after a seek | Usually 1.1 to 2.3 s, one outlier of 6 s |
| Repeat `PlaybackInfo` with pinned blocks | 0.10 to 0.47 s |
| First HLS transcode segment | 0.5 s |
| Probing all 4 videos | 14 MiB read out of 4.4 GiB |
| Flood waits | 0 |

A bot's first read has to open a connection to the file's data center. `bench` shows this as about
5 s before its first block. The service now makes one small read with every bot at startup, and the
first bytes after a restart then took 0.28 s at uncached positions.

Telegram sometimes returns less than the requested block, so `FetchBlock` joins short
answers. `bench` made 277 calls for 256 blocks.

## Playback in a real client

Tested with Jellyfin 10.11.8 and its web client in Chrome. The relied-on behaviours are also
present in the v10.11.8 source: range forwarding, probing on `PlaybackInfo`, and no probe on
a metadata refresh.

- An H.264 MKV played with `DirectPlay` in real time, so the browser read from the gateway.
- Starting that file at 52 minutes began at once from the requested position.
- An MP4 with anamorphic video played as `Transcode` with reason
  `AnamorphicVideoNotSupported`. Video and audio were copied, so this was a remux.
- Stopping playback stopped ffmpeg and all Telegram reads.

With one tab, seeking to 3 positions resumed playback in 1.3 to 1.6 s each.

The same check on Jellyfin 12.4, served by the managed copy through the one port: one Chrome
tab, DirectPlay of the H.264 MP4, `video.seekable` covering the whole duration, and
`Playing/Seek` moving the picture from 30 minutes to 15 minutes. A range request to the
gateway returned `206` with `Accept-Ranges: bytes`.

Several open tabs of the web client share one session, so their position reports mix and
commands reach only one tab. Use a single tab when testing, or seeking appears broken.

### Reads of the whole file

**Subtitle extraction.** When a client asks for an embedded text subtitle as a separate document,
Jellyfin runs ffmpeg over the whole file. One 960 MiB MKV took 69 s unlimited. With an `Embed`
subtitle profile, `PlaybackInfo` reports delivery `Embed`, gives no subtitle URL and starts no
extraction, but Jellyfin Web asks for `External`. See the subtitle archive below.

**Remux and transcode.** ffmpeg reads as fast as it can, not at playback speed. Jellyfin's Throttle
Transcodes setting does not help: its code requires a local input file, and a measured remux read
435 MiB in 45 s with it off and 575 MiB with it on.

So the gateway limits ffmpeg, recognised by its `Lavf` user agent: a 64 MiB burst, then three times
the file's average bitrate with a floor of 2 MiB/s. The budget belongs to the file, not the
connection, because ffmpeg reconnects whenever it seeks. It resets after a minute without reads. Probes are exempt. On a 5 Mbit/s file this read
148 MiB in 45 s with no late segment. An MP4 with its index at the end read 194 MiB in 31 s, and the first remux segment arrived in about 1 s. The burst can cause short flood waits. Blocks already in the cache are not limited, because they cost
Telegram nothing.

## Subtitles

The approach comes from Sushi: subtitles are metadata, not content. A server only needs to know
which languages a file has, and the first bytes of the file answer that.

1. ffprobe reads the container header through the gateway. Those blocks are pinned, because
   Jellyfin reads the same bytes on every `PlaybackInfo`.
2. Tracks tagged English or left untagged may be mislabeled. Up to four are checked against
   `SUBTITLE_LANGUAGE` by saving the first 12 MiB to a temporary file and running ffmpeg on it, so
   it cannot read further.
3. The rule in the README decides whether to fetch an online subtitle. The picker takes the matching
   season and episode, and otherwise prefers a full dialogue track from the closest release.
4. The subtitle is sent with `POST /Videos/{id}/Subtitles`, then the first `PlaybackInfo` runs.

Several languages mean one `subtitles.Resolver` for each. `ResolveAll` uses the tracks that were measured once and
one sample of the text for all of them. A language that is offered already, from a file beside the video, the channel
or an earlier search, is skipped. So when one language fails and the file is tried again, the others are neither
downloaded nor translated twice. Only the built-in media server does this. Jellyfin keeps every upload, and a second
check would add the first language again.

A file with an outcome is not checked again, except for `not-found` on a title somebody wants. `Worker.Retry` does
that for the languages that are missing, and `files.subtitle_next` says when. It has a loop and a copy of the worker of
its own. The normal check runs inside the sync loop, only after something was posted, so a favorite would wait up
to an hour there and a long translation would hold up the next sync. A limit that is reached (`ErrLimited`) ends the
pass. The file keeps its outcome, because neither a translation nor `not-found` may take the place of what the
provider could have. A used-up daily quota (`QuotaError`) is the exception: only that file waits, until the quota is
back, because the other files may need nothing from that provider.

OpenSubtitles (`opensubtitles.go`) is the one source that knows a video by its bytes. The hash is the size plus the
first and last 64 KiB, read as two ranges of the stream URL with the background header. One search carries the hash
and the TMDB ids. A hash match is downloaded before SubDL is asked, and any other result only after SubDL had
nothing, because a key without a login gets about 5 downloads a day. Each lookup spends at most one, and none goes
to translation sources.

A translation starts from an English subtitle that came with the video when there is one. The tracks in
`extsubs.Store` cost nothing. Otherwise the tracks inside the video are read through its index with
`pool.Open`, which fetches only the pages it needs. The block cache of the player would load almost the whole file.
A track counts only if it holds at least 2 cues a minute, ends near the end of the video and is written in
English, because tags are often wrong.

The order in step 4 is required. `MediaSourceManager` holds a singleton `DirectoryService` whose
folder cache never expires, and every `PlaybackInfo` on a `.strm` refreshes the item from that cache.
A subtitle added after the first `PlaybackInfo` stays invisible until Jellyfin restarts. With
`SaveSubtitlesWithMedia` off, each upload goes to a metadata folder belonging to that one item, so a
new episode works even when its season folder is already cached.

No language is assumed. Everything specific to one comes from `internal/lang` or from the setting,
so a change of language only changes data. Two details are worth knowing:

- The sub-plus.ir search is fuzzy even for an IMDb id: `tt0111301` also returned `tt0111701` and
  `tt0117301`, which are different films. Only a pack whose own id matches is accepted, and a
  picked `.srt` must also end between 60% and 115% of the running time. One pack for a 102 minute
  film stopped at minute 59. An unknown `l` value is also not an error upstream, as it silently
  answers in Persian, so only documented values are sent.
- The language detector is reliable on a few kilobytes and wrong on whole files, where it called
  Persian Uyghur. Its input is capped at 4000 bytes.

Measured with real channel files, with outcomes for each language:

| File | fa | en | de | fr | ru | ko |
|---|---|---|---|---|---|---|
| Street Fighter, no subtitle tracks | online | online | not found | online | not found | off |
| Where the Mask Ends, 33 tracks without Persian | not found | embedded | embedded | embedded | embedded | embedded |

Measured on Jellyfin 10.11.8:

| Path | Time | Telegram reads | ffmpeg extraction |
|---|---|---|---|
| Extraction from an embedded track | 69 s | 960 MiB | Yes |
| Uploaded online subtitle, 1039 cues | 0.28 s | None for the subtitle | No |

Jellyfin marks an uploaded subtitle as available, not as the default, so showing it automatically
depends on the user's subtitle preferences.

### Subtitle archive

Identifying tracks needs only the head of a file, but their text is spread through all of it. So
each file is handled once, in the background, and the result is kept in the channel.
`internal/subarchive` takes the cheapest source available:

1. An archive already in the channel, which needs no video read.
2. Tracks Jellyfin already extracted, found complete in its cache.
3. The container's own index. Matroska cues and the MP4 sample table say where each line of dialogue
   is, so only those bytes are read, usually well under 1% of the file. Pieces closer than 4 KiB come
   in one read, because the tracks of a film lie side by side. On films with 43 tracks that halves
   the calls to Telegram, from about 3500 to 1750.
4. One ffmpeg pass over the file, when the index lists only the video. It is sent with the
   `X-Jftg-Background` header. The gateway limits that request to `SUBTITLE_EXTRACT_MB_PER_SEC` and
   holds it for 20 s after somebody watches something.

Without an external Jellyfin there is no source 2, the tracks come from the measurements of the file, and
only text tracks are taken. An archive that lacks a track wanted here is made again.

The newest post is handled first, after files a person sent by hand. Sources 1 to 3 and source 4 have
a loop each, and so does the hourly check of the cache. A whole read of a 2 GiB file took 45 minutes,
and a new film must not wait for that.

In a shared library a file is claimed right before its work starts. The claim is written in the
caption and read back after 4 s, and the claim that is there by then wins. A claim lapses after two hours
and counts from the caption's edit date, so a renewed claim must differ from the old one: writing the
same text edits nothing.

**Automatic reads are not playback.** Any plain read through the gateway counts as somebody watching.
For 20 s after it, background reads pause and three bots are kept for playback. Reads the service
causes itself must therefore say so. A call that makes Jellyfin read a file runs inside
`Engine.BeginProbe`. The service's own short reads send `X-Jftg-Background: short`, which changes
nothing about their speed.

The tracks go to `<data>/subtitles/<first 2 of id>/<dashed id>/<index>.<ext>`, which is where
Jellyfin looks. Four details matter:

- **All extractable tracks are needed.** On a request for one embedded track, `SubtitleEncoder`
  extracts every track missing from the cache.
- **The index moves.** Each external subtitle shifts the index Jellyfin shows for embedded tracks, so
  archives store the position in the file and the index is worked out when installing.
- **Empty files count as missing.** A track with no cues gets a placeholder.
- **The `.strm` modification time must not change.** When it does, `MetadataService` deletes the
  extracted data of that item. It then saves the old time from its singleton folder cache, sees a
  change again, and deletes again on every `PlaybackInfo` until Jellyfin restarts. The service keeps
  the old time when it writes a new address. A check at startup and every hour restores anything
  missing from the channel.

A track in the user's language below 2 cues a minute is treated as hollow. Normal dialogue runs near
10 a minute. A real file had 50 cues in 71 minutes, and its track was replaced by a 1105 cue
subtitle. The replacement is applied again on every restore.

Measured with 4 real files, on Jellyfin 10.11.8:

| Measurement | Result |
|---|---|
| Extracting from a 657 MiB file at the 3 MB/s limit | 4 min 11 s, one track |
| Archive of a file with 33 tracks | 726 KB |
| Restoring 3 files from the channel after the cache was lost | Under 3 s, 0 MiB of video read |
| Fetching all 33 tracks through Jellyfin afterwards | 3.6 s, 0 video blocks, 0 extractions |
| Replacing the gateway token | 0 cache deletions, 0 extractions, old token refused |
| Playing in Web with an embedded track selected | No extraction |

## Mirror index

Once a day a mirror whose files changed gets a new `kino-index.json.gz`
from a bot, and the old one is deleted (`internal/mirrorindex`). The bot lists the mirror channel itself, by
message id: message number, document id and size of every video and subtitle file. Nothing comes from the
local database. The caption carries `jftg-index:1;c=<channel>;h=<sha256>;pk=…;s=…`, so the file cannot be
edited or posted as the index of another channel.

An installation that copies from that mirror reads new posts from the history as before. Below the top of the
index it asks only for the listed messages it has not copied yet. **The index is never believed on its own.**
Each post is read live, and one that is another file than listed drops the index, and the history is read.

The signature does not say who owns the key, and the owner of a mirror can sign any list, because the key is
on their computer. What a false list can do is leave files out. It cannot add one.

A file is copied into a mirror once, told by its Telegram document id. The record of copies can be behind
the channel, as after a restored backup, so after a start the mirror is read from the last recorded copy, and
what it already has is recorded instead of copied. After a restore, copying from other channels also waits
until the library channel is synced.

## Shared library

Off by default (`SIGNED_LIBRARY`). Several installations, each with its own Jellyfin and bots, can read one
channel. Files that people post are posted again by a bot with a caption that every installation can read,
so a title is identified once and its subtitles are extracted once. With it on, only such posts are indexed.

The state of a file is the **first line of its caption**, so anyone who opens the channel sees it, and nothing
else is posted:

| On | Status | Meaning |
|---|---|---|
| raw file | 🔎 `review` | a bot is identifying the file. A signed claim line sits under it |
| raw file | 📤 `indexed` | its signed post exists |
| raw file | ⛔ `rejected: reason` | `unidentified`: no title was found. `no-episode`: a series is named, no episode of it. `other-film`: a TMDB id given without a link is not the film the name says. A reply with a full themoviedb.org link takes it up again |
| signed post | 💬 `subtitles` | its subtitles are being prepared. A claim line sits under it |
| signed post | ✅ `ready` | finished. Only these are copied to mirrors |

A signed post looks like this. What a person wrote on a raw file stays below its status line.

```
✅ Ready
The Hardacres
🎬 Episode · TMDB 231751 · IMDb tt28489780 · 480p
🔊 Audio: fa (dubbed) · en (original)
💬 Soft: fa (srt) · Hard: unknown
jftg:2;k=e;t=231751;i=tt28489780;q=480p;se=1;ep=6;fu=<file_unique_id>;h=<content hash>;oh=<OpenSubtitles hash>;du=2760;ss=fa.srt@3;au=fa.dub@1,en.orig@2;hs=unknown;sa=yes;st=ready;ah=<archive hash>;d=<doc>;z=<size>;pk=<public key>;s=<signature>
#tm_tv_231751_1_6_fa_fa
```

The line says what a reader can check for itself, and where to look:

- `fu` is Telegram's `file_unique_id`, so a bot that speaks only the Bot API can match the file. It must agree with `d`.
- `h` and `oh` name the content, from the first and last blocks of the file (`internal/fileid`). They survive a new
  upload, which `d` and `fu` do not. `oh` is the OpenSubtitles hash, so subtitle sites can be asked too.
- `du` is the running time, and `ss` lists the soft subtitle tracks with their stream numbers (`fa.srt@3`), so a reader
  need not probe the file to find them.
- `au` lists the audio tracks as `lang.role@stream`. The role is `dub` for a track in another language than the film or
  series was made in, `orig` for the original, and left out when nobody can tell. The original language comes from
  Seerr (TMDB) when it runs; a tag in a track title ("Dubbed", "Original", "دوبله") wins over it. Without either,
  only the languages are listed. A post with several audio tracks or several subtitle tracks says so in these two
  fields, and a line without `au` is read as before.
- `ah` names the subtitle archive that answers the post, so it is checked after it is downloaded.
- `pk` is the key that signed the line. It travels with the line, so a post that is only forwarded, with no sender and
  no reply link, still verifies anywhere.

The hashtag ends the caption: `#tm_m_<tmdb>` for a film, `#tm_tv_<tmdb>_<season>_<episode>` for an episode.
When the tracks are known, a language suffix follows: audio, then subtitle, as lower-case ISO 639-1
codes where a two-letter code exists (`#tm_tv_231751_1_6_fa_fa` is Persian audio and Persian subtitles).
Audio with no subtitles stops after the audio code (`…_en`). Subtitles with an unknown audio language
write `none` in the audio slot (`…_none_fa`). Neither known leaves the original hashtag, with no suffix.
The audio code is the first audio track. The subtitle code is the preferred subtitle language when that
track is present, otherwise the first subtitle track. The signature
covers every field, including the document id, the size and the status, so a caption copied onto another file fails, and a post cannot be
marked ready without the key. Forwards and copies keep the document id, so a mirror copy still verifies.

**A claim is an edit of the caption.** A bot that takes a file edits the first line to the work's status and
signs a claim line under it: `jftg-claim:1;op=review;m=<message>;ttl=7200;pk=<key>;s=<signature>`. The claim carries
its own public key, so any installation can check it without a list of keys. It lapses `ttl` seconds after the
edit date of the message. A claim written now does not win yet: the next pass reads the caption again, and the claim
that is still there is the one that counts. Two installations that edit at the same moment therefore agree, because
a caption holds one. Subtitle work claims the signed post in the same way. When it is done the post is signed again as
`ready`. One pass takes up at most five files.

`internal/mirror` copies a post only when its status line and its signed line both say ready. The indexer reads
`subtitles` posts again on every sync tick (`RefreshStatus`), so the catalog sees `ready` soon after a bot writes it.

### The subtitle archive has a caption too

The archive is posted as a reply to the signed post, and its caption says what it is:

```
💬 Subtitles: The Hardacres
jftg-subs:1;vd=<video document id>;vh=<video content hash>;ah=<archive hash>;ss=fa.srt@3;pk=<public key>;s=<signature>
#tm_tv_231751_1_6_fa_fa
```

`vd` and `vh` tie it to its video, so it still finds the video after a forward, a copy or a new upload. `ah` names its
own bytes: `ah` of the video post and of the archive agree, and a reader checks the downloaded bytes against it before it
installs anything, so a wrong archive from another installation is ignored with a warning. It carries the same hashtag
as the video, so one search finds both. An archive is also found by the document id at the end of its file name, not by
the message id of the video.

A mirror copies a ready video together with its archive, one right after the other. A post that says it has an archive
(`sa=yes`) waits until the archive has been seen. An archive that shows up after its video went is sent later.

### A subtitle that was found, posted under its video

Off by default (`SHARE_SUBTITLES`, or the switch on the Shared library page). With it on, a subtitle the check found on
a site or in another channel, or made by translating, is posted as a plain `.srt` or `.ass` reply to the signed post.
It is not a `jftg-subs-` archive, so it can never take the place of the tracks taken out of the video.

The channel keeps no caption for a subtitle file, so the name carries what a reader needs:
`Title S01E02 1080p.kino-shared.fa.srt`, or `….kino-shared.machine-translated.fa.srt`. The caption is signed like the
one of an archive. A machine translation says so in words, has `srt.mt` as the codec of its signed line, and gets no
language hashtag, so a search from another library does not take it for a subtitle somebody made. A player of the
built-in server lists it as "Machine translation" (an external Jellyfin is given the text without that name), and a
subtitle somebody made wins over it.

Only subtitles found while the switch is on are posted, and a post that fails is not tried again. Mirrors do not copy
these files. They are deleted with their video.

### Subtitles shared between installations

`internal/subindex`. It needs no shared library. The user makes a **public channel** once, from the Subtitles page
(`cmd/kino/subchannel.go`). It is stored as state in the catalog and is not a mirror, so no video is copied there; it is
in the list of channels that move to another account.

- **Posting.** A subtitle from a site, a translation, and each whole text track taken out of a video (one per chosen
  language) is posted as a file with the hashtag `#sub_tm_<m_ID | tv_ID_S_E>_<lang>[_mt]_s<video bytes>` in its
  caption. What came from Telegram is not posted again. The catalog table `subtitle_posts` remembers what was posted and
  is the queue of links: the publisher of the mirror links also hands these to the hashtag index.
- **Lookup.** The order is: the user's own files, a shared subtitle made by a person, the sites, a shared machine
  translation, translating. A video that takes no translation is not given a shared machine one either.
- **Announcements.** The keeper that subscribes to requested titles (`internal/hashindex/watch.go`) also subscribes to
  the missing subtitles: `#sub_tm_m_<id>_<lang>_*`, or `#sub_tm_tv_<id>_*_<lang>_*` for a whole series. One keeper does
  both, because a library bot has one handler per index bot and 500 subscriptions. An announced subtitle makes the files
  it may fill due, and `Worker.Retry` checks them like on any other day (`internal/prepare/missing.go`).
- **The index bot's answer** reaches a library bot as an update. Telegram does not let a bot read a chat's history.
- **A stranger's file is checked.** Only `.srt` and `.ass` up to 1 MiB, the same size or the same picture size as the
  video, at least 20 lines of text in the language, and times that fit the running time. The embedded timing is not
  compared.
- After a failed query the index is left alone for 5 minutes, so a check never waits on it twice in a row.

Subtitles found before the channel was made are not posted.

### Nobody vouches for a key: the post is checked against its file

A signature proves who signed, not that the line is true. So an installation does not keep a list of keys
(`internal/sign`, `Checker`). It looks at the file instead:

1. The signature must verify under the key in the line, and the line must name this document and size.
2. This installation's own key is believed. A key added by hand is believed too, for those who want that.
3. Any other key: the post is compared with its file. That reads the first and last block (two or three blocks) and the
   head of the file: the content hash, the OpenSubtitles hash, the running time and the subtitle tracks must be what
   the caption says. The result is kept, so the same post is checked once.
4. A key earns a record. After 20 posts that were all right, only about one in twenty is checked. A key with three wrong
   posts is ignored for a day. A check that could not be made, because Telegram did not answer, is not a verdict and
   changes nothing.

### What was measured on real Telegram (2026-11-06 and 2026-11-07)

- **A bot cannot read another bot's message in a supergroup.** `channels.getMessages` returns it only to the bot that
  posted it. Turning Group Privacy off for the reader did not help. Telegram's FAQ says bots do not see other bots'
  messages in groups, and the newer Bot-to-Bot Communication Mode is documented for updates only. So a library in a
  supergroup, or in its topics, cannot be shared by bots. A bot also cannot turn topics on (`toggleForum`) or list them
  (`getForumTopics`).
- **In a channel there is no such limit.** All four bots read every subtitle archive that a bot had posted in the real
  library channel, and the sender of a channel post is anonymous.
- On the real channel, with a scratch catalog: bots **edit the caption of a file a person posted**; the edit date comes
  back and a claim written in one pass is recognised in the next; a file went `review` to `indexed` in two passes; and
  `sendMedia` with the document **keeps the same document id**, so a repost is the same file. A full caption was 346
  characters.
- Telegram's `file_unique_id` is the document id with a type, so it equals the id the bots read over MTProto.
  `internal/fileid` computes it, and the content hashes.
- **A second installation with another key**, which had never seen the first, checked three posts against their files
  ("checked against the file, right") and indexed them with no title lookup. A post with a valid signature and a wrong
  content hash was refused by both installations and never counted. A mirror of that second installation copied
  only the post that was `ready`.
- Jellyfin answers a series search with two entries for one show: the TMDB entry has a name in the server's metadata
  language, and the entry with the original name has only an IMDb id. `pickMeta` joins entries of the same year. Before
  that a file named after its show was rejected as unidentified.
- Three qualities of one episode were each extracted once (260, 445 and 828 MiB), archived with a signed caption, and
  marked ready. A second installation then mirrored each video followed by its archive two seconds later. All three
  archives have the same `ah`, because the subtitle text is the same.
- Versions of one episode: after a probe the alternate version shows its URL, not its path. A match by URL now counts
  when the item is in the file's own folder, so the subtitle worker no longer skips it.

## Not verified yet

- Dragging the seek bar by hand. Seeking was tested with the remote seek command in one tab.
- Playing an `Embed` track in a real player such as mpv. Only the absence of extraction was measured.
- TV and mobile clients.
- A high-bitrate file. The largest bitrate tested was about 5 Mbit/s. The measured speed
  is above what a 100 Mbit/s remux needs, but that has not been played.
- Image subtitles such as PGS, and subtitle files posted to the channel, on real data. The channel
  test file had none of either. Matching posted files has unit tests only.
- Versions of one episode, which are written with a `tg<id>` suffix.
- Long sessions, where `FLOOD_PREMIUM_WAIT` may appear after tens of gigabytes.
- A whole library. Extraction has run on 3 files.
- The real upload speed of a user session, which may change the default pace.
- A Premium account, a file larger than the account can send (`too_big`), flood waits, and long sessions.
- A `mismatch` after a real corrupted upload. It has a unit test only.
- A bot reading a Premium upload larger than 2 GB.
