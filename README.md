<p align="center">
  <img src="docs/images/banner.svg?v=2" alt="kino" width="100%">
</p>

<p align="center">
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/Aryan-mor/kino?logo=go"></a>
  <a href="LICENSE"><img alt="License: GPL-3.0" src="https://img.shields.io/badge/license-GPL--3.0-blue.svg"></a>
  <img alt="Platforms" src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux-lightgrey">
  <a href="CONTRIBUTING.md"><img alt="PRs welcome" src="https://img.shields.io/badge/PRs-welcome-brightgreen.svg"></a>
</p>

# kino

A media server in one small program, with a private Telegram channel as its storage.

Kino speaks the Jellyfin API itself. Type its address into Fladder, Swiftfin, Findroid, Infuse, Streamyfin or
another Jellyfin app, sign in and press play. No Jellyfin has to be installed. Kino reads the video
from Telegram through a pool of bots and sends it to the app as it is, with seeking.

Where this is going is in [PLAN.md](PLAN.md).

Kino was formerly jellyfin-telegram. An old jellyfin-telegram install does not update to Kino by itself: install
Kino with the steps below.

<p align="center">
  <a href="https://aryanmoradi.com/work/kino">
    <img src="https://aryanmoradi.com/video/kino.gif" alt="A short video of how kino works" width="90%">
  </a>
</p>

New here? [This page explains what kino is](https://aryanmoradi.com/work/kino),
with the full video. Feel free to contribute: see [Contributing](#contributing).

<p align="center">
  <img src="docs/images/architecture.svg" alt="How kino connects Telegram and Jellyfin" width="90%">
</p>

The service is one binary for Windows and Linux. It needs no CGO, no FUSE and no database server. A
desktop app sets it up and changes its settings.

## Screenshots

### Kino desktop app

Manage your library, connection addresses, requests, and Telegram bot pool from one desktop app.

<p align="center">
  <img src="docs/screenshots/kino-overview.png" alt="Kino desktop app overview showing library stats, bot pool, cache, and player connection addresses" width="100%">
  <br>
  <em>Overview — library stats, bot pool health, cache usage, and one-click addresses for Fladder, Swiftfin, Findroid, and Infuse.</em>
</p>

<table>
  <tr>
    <td width="50%" align="center">
      <img src="docs/screenshots/kino-requests.png" alt="Kino requests screen for discovering and requesting movies and series from Telegram" width="100%">
      <br>
      <em>Discover &amp; requests — search for films or series and let Kino find and add them from Telegram (also works from Fladder and Streamyfin via the built-in Seerr API).</em>
    </td>
    <td width="50%" align="center">
      <img src="docs/screenshots/kino-bots.png" alt="Kino Telegram bot pool and send-a-video-to-bot intake screen" width="100%">
      <br>
      <em>Telegram bot pool — parallel read bots for fast seeking, plus direct video intake by forwarding any video to a bot.</em>
    </td>
  </tr>
</table>

### Playback (Fladder &amp; Jellyfin clients)

Kino speaks the Jellyfin API natively, so you stream your Telegram library straight into **[Fladder](https://github.com/DonutWare/Fladder)**, Swiftfin, Findroid, Infuse, Streamyfin, or any other Jellyfin client — direct play with seeking, subtitles, resume, next up, and playlists.

<table>
  <tr>
    <td width="50%" align="center">
      <img src="https://raw.githubusercontent.com/DonutWare/Fladder/develop/assets/marketing/screenshots/Tablet/Player.png" alt="Direct video playback in Fladder" width="100%">
      <br>
      <em>Direct playback in Fladder — instant seeking, audio tracks, and subtitles streamed directly from Telegram.</em>
    </td>
    <td width="50%" align="center">
      <img src="https://raw.githubusercontent.com/DonutWare/Fladder/develop/assets/marketing/screenshots/Tablet/Dashboard.png" alt="Media library dashboard in Fladder" width="100%">
      <br>
      <em>Library browsing in Fladder — posters, recently added, continue watching, and favourites served by Kino.</em>
    </td>
  </tr>
</table>

<sub>Playback and library screenshots courtesy of <a href="https://github.com/DonutWare/Fladder">Fladder</a>.</sub>

## Quick start (about two minutes)

You do not need Go, Git, Node or a terminal full of steps. One command installs it, starts it at
every login and opens the desktop app. There you type your **phone number** and the code Telegram
sends you. The channel, the bots and the media server are created and configured for you.

**Windows.** Download [`install-windows.cmd`](https://github.com/Aryan-mor/kino/releases/latest/download/install-windows.cmd)
and double-click it. That is the file to get. Or paste this in PowerShell:

```powershell
irm https://github.com/Aryan-mor/kino/releases/latest/download/install.ps1 -OutFile $env:TEMP\kino-install.ps1; & $env:TEMP\kino-install.ps1
```

To install it yourself, download [`kino-windows-amd64.zip`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-windows-amd64.zip)
from the [latest release](https://github.com/Aryan-mor/kino/releases/latest). Unpack
it into `%LOCALAPPDATA%\kino` and install the app,
[`kino-desktop-windows-x64.exe`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-desktop-windows-x64.exe).
The app starts the service and takes you through the setup. Neither file is signed, so Windows warns the
first time: click **More info**, then **Run anyway**.

**Linux.** Paste this in a terminal. That is the file to get:

```shell
curl -fsSL https://github.com/Aryan-mor/kino/releases/latest/download/install.sh | sh
```

To install it yourself, download the archive for the machine from the
[latest release](https://github.com/Aryan-mor/kino/releases/latest), unpack it into
`~/kino` and run `./kino`. Then open the app for the same machine.

- A normal PC: [`kino-linux-amd64.tar.gz`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-linux-amd64.tar.gz)
  and [`kino-desktop-linux-x86_64.AppImage`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-desktop-linux-x86_64.AppImage)
- A Raspberry Pi or other ARM64 machine: [`kino-linux-arm64.tar.gz`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-linux-arm64.tar.gz)
  and [`kino-desktop-linux-arm64.AppImage`](https://github.com/Aryan-mor/kino/releases/latest/download/kino-desktop-linux-arm64.AppImage)

On a server without a screen the installer leaves the app out and prints an address and a code. Install
the app on another computer, choose **Connect to another computer**, and type them there.

**Nightly.** Same installers, but the build is the nightly one. A nightly install only offers newer
nightlies. A stable install only offers stable releases. Run the installer again to update; it
stays on the channel it was installed with.

Windows: download [`install-nightly-windows.cmd`](https://github.com/Aryan-mor/kino/releases/latest/download/install-nightly-windows.cmd)
and double-click it. Linux:

```shell
curl -fsSL https://github.com/Aryan-mor/kino/releases/latest/download/install.sh | JFTG_CHANNEL=nightly sh
```

The installer also puts **Kino** in your Start menu or applications menu. Open it any time
to change a setting. The service keeps running when the app is closed.

When the setup finishes, Kino is at `http://127.0.0.1:8099`. Type the address of that computer into
your Jellyfin app. The user name and password are in the app under **Settings**, **Connection**.

On a TV or phone, choose **Quick Connect** instead of typing the password, and enter the code it shows in the
app under **Users**.

Posters, descriptions and episode names come from TMDB with a key that is built in. To use your own, put a
free [TMDB key](https://www.themoviedb.org/settings/api) into `.env` as `TMDB_API_KEY` and restart.

**Updates.** A release is published when someone runs `pnpm release:stable` or
`pnpm release:nightly`. Stable versions are `X.Y.Z`. Nightly versions are `X.Y.(Z+1)-nightly.K`
(a prerelease of the next stable, so they sort above `X.Y.Z`) and do not move the stable download. The app tells you about
a newer build on the same channel and can install the service part itself. **Check now** on the
*Connection* page looks right away. To update both the service and
the app, run the same install command again: your settings and library are kept.

**Something went wrong?** See [Troubleshooting](docs/TROUBLESHOOTING.md): every common error
message and what to do. Everything else in this file is optional detail.

## Features

- Built-in media server with the Jellyfin API: use the Jellyfin apps you know, with nothing else to install
- Direct play only: files are sent as they are, never transcoded
- Users, resume, next up, favourites, playlists and watched state, kept in one SQLite file
- Collections: administrators make them in an app, and films of one TMDB collection are grouped by themselves
- Quick Connect: sign a TV in with a six-digit code instead of a password
- Apps on the home network find the server by themselves
- Watch together: several devices play, pause and seek at the same moment, in apps that support Jellyfin's SyncPlay
- Play from this computer: folders of videos stand in the library beside the ones in Telegram, without being uploaded
- Skip intro and credits, from the named chapters of MKV files
- The next episode is read ahead before the present one ends
- Daily backup, on by default, of the library index, users and watched state to your own channel, restored by itself on a new computer
- Parallel bot pool for fast reads, with HTTP range support and seeking
- Zero-config setup in a desktop app
- Everything on one port (8099): the media server, streams and the settings API of the app
- Automatic Movies/Shows naming with TMDB matching
- Subtitle detection and online fetching, with rules for which files it is done
- AI apps can search the library and request titles over MCP, and terminal commands manage a running Kino
- Send a video to one of your bots with its TMDB id, and it is added ahead of the queue
- Send a Telegram bot link, or forward a post that holds one, and the bot opens it and sends you the file
  (a post with a video of its own is asked about first)
- Optional external Jellyfin, Seerr, channel forwarding and local media upload

## Languages

The app asks for a language first. You can change it later, at the bottom of the side menu. The choice is saved on this computer.

| Code | Language |
| --- | --- |
| `en` | English |
| `fa` | فارسی |
| `de` | Deutsch |
| `tr` | Türkçe |

The strings live in [`desktop/src/renderer/src/locales/`](desktop/src/renderer/src/locales). The English text is the key, so there is no English file. Persian, German and Turkish are the translations. A test fails when a text is missing or no longer used.

A new language is a new `<code>.json` file there. The app only offers `en`, `fa`, `de` and `tr` until that code is added to the list in `desktop/src/renderer/src/lib/i18n.ts` and `NormalizeUILanguage` in `internal/config/config.go`.

## Contents

- [Screenshots](#screenshots)
- [Features](#features)
- [Languages](#languages)
- [What you get](#what-you-get)
- [Requirements](#requirements)
- [Quick start](#quick-start-about-two-minutes)
- [Install from source](#install) ([Windows](#windows), [Linux](#linux))
- [First run and setup](#first-run-and-setup)
- [Using the app](#using-the-app)
- [Sending a video to a bot](#sending-a-video-to-a-bot)
- [The media server](#the-media-server)
- [Using a Jellyfin instead](#using-a-jellyfin-instead)
- [Opening it from another device](#opening-it-from-another-device)
- [Settings reference](#settings-reference)
- [How files are named](#how-files-are-named)
- [Subtitles](#subtitles)
- [Optional extras](#optional-extras)
- [Commands](#commands)
- [AI apps (MCP)](#ai-apps-mcp)
- [Limits](#limits)
- [Development](#development)
- [Contributing](#contributing)
- [Security](#security)
- [Legal and acceptable use](#legal-and-acceptable-use)
- [License](#license)
- [Thanks](#thanks)

## What you get

**Core**

- **A media server over Telegram.** Upload videos to a private channel and they appear in your app,
  with seeking, posters and metadata. Nothing is stored on your disk except a
  small block cache, pictures and subtitles.
- **Bot pool for speed.** You give any number of bots, each an admin of the channel. Blocks are
  read from all bots in parallel, so more bots mean more throughput.
- **Nothing else to run.** The Jellyfin API is part of the program. You can still point it at a
  Jellyfin you already run, or let it download and run a private one.
- **One port.** The media server, the streams and the settings API of the app are all served on port 8099.
- **Automatic naming.** File names and captions become `Movies/Name (Year)` and
  `Shows/Name/Season 01`, with TMDB matching. A TMDB id in the caption gives an exact match.
  Home videos with no match get a `movie.nfo` and the Telegram thumbnail as poster.
- **Subtitles in any language.** Tracks are detected from the first bytes of each file. Missing
  ones are fetched online. Files you post to the channel are used first.
  You pick one or more languages with one setting.
- **Desktop app.** Add bots, change the channel, see the library, and follow the steps to open
  it from another network. It can also manage a service on another computer.
- **Videos by bot.** Send a video to one of your bots with its TMDB id, and it is in the library in a
  moment, ahead of everything that waits.
- **Bot links by bot.** Paste a start link such as `https://t.me/SomeBot?start=…`, or forward a post
  that holds one. The signed-in account opens the link, the bot sends you the file, and a video
  gets a button that asks whether to index it.

**Optional extras** (all off by default)

| Extra | What it does | Needs |
|---|---|---|
| Seerr | Request films and shows from a web page, at `/seerr/` | An [external Jellyfin](#using-a-jellyfin-instead). It is downloaded once, about 150 MB, and runs as a normal process |
| Channels | Forward films and series from other Telegram channels into your library channel, server side, with nothing downloaded here | A Telegram user account |
| Local media | List videos already on this computer, upload the ones you pick, optionally delete the local copy afterwards | Nothing extra |
| Play from this computer | Folders of videos in the library without uploading them | The built-in media server |

## Requirements

With the Quick start and **Automatic** setup you only need a Telegram account (your phone number).
The list below is what Manual setup needs, and the app creates all of it for you otherwise.

- A **private Telegram channel** that holds your videos
- **One or more bots** from [@BotFather](https://t.me/BotFather). Every bot must be an **admin**
  of that channel, with permission to post (used for subtitle archives).
- `api_id` and `api_hash` from [my.telegram.org](https://my.telegram.org) under *API development tools*
- **Go 1.25.5 or newer**, only to build from source
- Optional: your own free [TMDB key](https://www.themoviedb.org/settings/api) in `TMDB_API_KEY`, for posters,
  descriptions and episode names
- Optional: `ffprobe`, to list every audio and subtitle track inside a video. The service looks in
  `PATH` and in the Jellyfin install folder. Without it, tracks are guessed from the file name.
- Only with an external Jellyfin: **10.11.8** or **12.4** (the tested versions)

### Telegram preparation, step by step

Skip this if you use **Automatic** setup (phone number only). It is for the Manual way.

1. Create a private channel in Telegram.
2. Talk to [@BotFather](https://t.me/BotFather), send `/newbot` and keep the token. Repeat for
   as many bots as you want.
3. Open the channel, then *Administrators > Add administrator*, and add every bot.
4. Go to [my.telegram.org](https://my.telegram.org), sign in, open *API development tools* and
   create an app to get `api_id` and `api_hash`.
5. Copy a link to any message in the channel (right click > *Copy Message Link*). The channel
   setting accepts that link or the numeric id.

## Install

The [Quick start](#quick-start-about-two-minutes) above is the normal way to install. This section
is for building from source, which needs Go, and for running it as a system service. The installer
already sets up start-at-login: a Task Scheduler task on Windows, a systemd user service on Linux.

### Windows

1. Install [Go](https://go.dev/dl/) (1.25.5 or newer) and [Git](https://git-scm.com/download/win).
2. In PowerShell:

   ```powershell
   git clone https://github.com/Aryan-mor/kino.git
   cd kino
   go build -o kino.exe ./cmd/kino
   .\kino.exe
   ```

3. Windows may ask to allow the program through the firewall the first time another device
   connects. Allow it on private networks.

Once the setup is done, Kino makes a Task Scheduler task named `kino`, so it starts hidden each time you
sign in to Windows. Set `KINO_AUTOSTART=false` in `.env` to leave that to yourself, then delete the task.

To start it with the computer, also before anybody signs in, run this once in the folder of the program and
choose **Yes** when Windows asks:

```powershell
.\kino.exe autostart
```

### Linux

1. Install Go 1.25.5 or newer (from [go.dev/dl](https://go.dev/dl/) or your package manager) and git.
2. Build and run:

   ```shell
   git clone https://github.com/Aryan-mor/kino.git
   cd kino
   go build -o kino ./cmd/kino
   ./kino
   ```

3. Optional, to keep it running across reboots, a systemd unit. Adjust the user and paths:

   ```ini
   # /etc/systemd/system/kino.service
   [Unit]
   Description=kino
   After=network-online.target docker.service
   Wants=network-online.target

   [Service]
   User=media
   WorkingDirectory=/opt/kino
   ExecStart=/opt/kino/kino serve
   Restart=on-failure

   [Install]
   WantedBy=multi-user.target
   ```

   ```shell
   sudo systemctl daemon-reload
   sudo systemctl enable --now kino
   ```

4. Optional, for the extras: install Docker and add the service user to the `docker` group.

The program reads `.env` and writes `data/` and `library/` in its working directory, so always run
it from the same folder (or pass `-env /path/to/.env`).

## First run and setup

### The easy way: the app

1. Open **Kino**. If the service is not on this computer yet, the app offers to install it.
2. If the service runs on another computer, choose **Connect to another computer**. Type the address and
   the code. The service prints both until the setup is done. The code stays the same after a restart. It is
   also in the file `panel.code` next to `.env`, and in the app on that computer.
3. Choose **Automatic** or **Manual**.
   - **Manual**: enter `api_id`, `api_hash`, the channel link and your bot tokens.
   - **Automatic**: sign in with your phone number (a code arrives in your Telegram app). If you
     set up a channel before, give a link to one message in it: the bots of yours that are admins
     there are found through @BotFather and reused. If not, a private channel and the number of
     bots you pick (6 by default, at least 2) are created and made admins for you. The account stays signed in
     for downloads, Channels and the shared library. Sign-in is allowed only from this computer
     or over Tailscale. It uses the `api_id` built into your build; under *Advanced* you can
     enter your own. Build with `-ldflags "-X github.com/Aryan-mor/kino/internal/config.DefaultAPIID=... -X github.com/Aryan-mor/kino/internal/config.DefaultAPIHash=..."`
     to ship one.

   The app also asks **where to keep the files**: one folder, used for the stream
   cache, the database, the sessions and the library (`data` and `library` are made inside it). It shows the free
   space and warns below 10 GB. Leave it as it is to keep them next to the program.

   The app then checks every bot against the channel and writes `.env` for you.
4. The first account is made: user `admin` with a random password, shown under **Settings**, **Connection** and
   saved in `DATA_DIR/kino-credentials.json`.
5. Type `http://<address of this computer>:8099` into your Jellyfin app and sign in.

Upload a video to the channel and within about a minute it is in your library.

### The manual way: `.env`

1. Copy `.env.example` to `.env`.
2. Fill in at least:

   ```ini
   TELEGRAM_API_ID=123456
   TELEGRAM_API_HASH=your_api_hash
   TELEGRAM_CHANNEL_ID=https://t.me/c/1234567890/5
   TELEGRAM_BOT_TOKENS=111:AAA...,222:BBB...
   SUBTITLE_LANGUAGE=en
   ```

3. Check the setup. This reports each bot, the channel contents, the gateway URL and the media server,
   and changes nothing:

   ```shell
   kino check
   ```

4. Optionally measure speed with one bot and with all of them:

   ```shell
   kino bench -bots 1
   kino bench
   ```

5. Start it:

   ```shell
   kino serve
   ```

## Using the app

The app talks to the service over plain HTTP, so signing in to Telegram and creating channels or bots
only works on the computer that runs the service, or over Tailscale. Closing the app does not stop the
service.

| Page | Use it to |
|---|---|
| Overview | See the library, the bots, the requests and the cache, and connect a player |
| Explore | Search for any film or series. Posters show what you have and what you can request. A film opens to its files: **Play** opens one in VLC, mpv, MPC or PotPlayer, deleting removes every copy of it from your Telegram channel for good, **Find a new version** goes on searching until another file arrives, and **Find another file** lists what Telegram has now. A show opens to its seasons: play an episode, or request a season. Without a search, the page lists the requests and what is trending |
| Channel | Change the library channel |
| Mirrors | Create a channel, or add one you already have, and choose what is copied there |
| Shared library | Share the library with another group. Under **Advanced**, [use it with another Telegram account](#another-telegram-account) |
| Home videos | Send videos from a folder on this computer |
| Subtitles | Choose subtitle languages, in the order you want them |
| Users | Sign in a TV or phone with its Quick Connect code, add people, change a password, delete a user |
| Accounts | Sign in the Telegram user accounts used by Channels and Local files |
| Bots | Create a bot here, or paste a token. A new bot connects on the next start. Choose who may send videos to the bots |
| Logs | See what the service did, and what went wrong |
| Auto-add filter | Choose which films and series are added by themselves |
| Rules | Choose which files get a subtitle found, translated or extracted |
| Sources, Direct files | Copy films and series from other Telegram channels |
| Sources, News channels | Watch channels that post a bot link instead of the film |
| Local files | Add folders of videos on this computer and upload what you choose |
| Upload pace | Set how fast and when files go to Telegram |
| Settings, Connection | Copy the user name and the password, or show the service on another computer |
| Settings, Backup | See the last backup, make one now, or turn the daily backup off |
| Settings, Addresses | Copy the home and Tailscale addresses, and the code for this app on another computer |
| Settings, Telegram API | Change `api_id` and `api_hash` |

Local files stays hidden until that feature is on. Sources and Upload pace stay hidden
until a Telegram account is signed in. Creating a mirror or a bot, and making a mirror public
or private, only work from this computer or over Tailscale.

### Another Telegram account

Both ways are under **Shared library**, **Advanced**. The account that owns the channel has to be signed in,
because only it can let others in. It stays the owner.

**Move this Kino to another account.** The channel, the library, the users and the watched state stay, and only
the bots are made again.

1. Do not sign out. Press **Sign in the other account**. It joins the channel and becomes an admin by itself.
2. The next step opens by itself. Pick bots this account already has, and Kino makes the missing ones. The old
   account adds them to the channel and the mirrors. A bot you pick gets a new token, so pick only bots that
   nothing else uses. If this fails, the old bots stay in use and you can try again.
3. Restart, then sign out the old account under **Accounts**.

The new account is not added to the Home videos channel, because that one is personal. Its bots are, so the
videos still play. The old bots stay admins of the channel. Moving back uses them again.

If you signed out the old account too early, press **Sign in the other account** and sign it in again. Then press
**Switch to this account** beside the new one.

**Let someone else run their own Kino on this channel.** Send them the invite link. When they have joined, press
**Give access**. In the setup of their Kino they choose **I already have a channel** and paste the channel
address shown under the link. Telegram does not let a new admin add bots at once, so their setup may show a list
of bots that wait. Type those under **Add the bots their setup made** before they go on.

Someone with access can change and delete files in the channel. To let a person only watch, add them under
**Users** instead.

## Sending a video to a bot

1. Open a private chat with any of your bots and send it a video, or forward one.
2. Send its TMDB id or its themoviedb.org link. You can also write that as the caption of the video.
   - `603` or `https://www.themoviedb.org/movie/603` for a film
   - `tv 1399 S01E02` for an episode
3. When an id is both a film and a series, the bot asks which one you mean. For a series it asks for the
   episode when you left it out.

The video is copied into your channel and added at once, ahead of the videos that wait in the queue. To
correct a wrong title, answer the video in the chat with the right id.

A video whose post also holds a bot link is not opened or added right away. The bot asks what to do:
**Movie or Series**, **Personal Video**, or **Check Links Inside**, which opens the links and sends you
their files.

You can also paste a Telegram bot link, such as `https://t.me/SomeBot?start=…`, or forward a post
that holds one. A signed-in account has to be present: a bot cannot open another bot. The account
joins what that bot asks for, views recent posts and presses a confirm button when the bot wants
that, then copies every file it receives. The file is staged in your library channel, sent to you,
and removed from the channel. A video arrives with **Index this video?**. Yes starts the same TMDB
talk as a video you sent yourself. No leaves the file with you. A link you send jumps ahead of
news-channel work. Up to three links can wait for one person.

Only the Telegram accounts signed in to the app may do this. Under **Bots** you can allow other people by
username or user id. Everyone else gets no answer. A video whose copy has not finished when the service
stops has to be sent again.

## The media server

Kino answers the Jellyfin 10.11 API at the root of its port. An app connects to it as it would to
a Jellyfin.

- **Libraries.** Movies, Shows, and Home once there is a home video.
- **Direct play.** The app gets the original file. If it cannot play a format, use an app with its own
  player, such as Infuse, or the VLC or mpv player inside Swiftfin and Findroid.
- **Accounts.** The first start makes one administrator. Choose the login with `KINO_ADMIN_USER` and
  `KINO_ADMIN_PASSWORD` before that. Add more people in the app under **Users**. Everyone has their own
  progress, favourites, playlists and watched marks. A new password signs out every device of that user.
- **Quick Connect.** Choose it in the player, then type its six digits under **Users** in the app. The app shows
  which device asks before you let it in. A code works once and for ten minutes.
- **Finding the server.** Apps that search the home network find Kino through UDP port 7359. If the search
  finds nothing, allow that port in the firewall, or type the address. Your own Jellyfin on the same computer
  uses the same port, and then only one of the two answers.
- **Skip intro.** Players that know media segments, such as recent Jellyfin apps, can offer to skip the
  opening, the recap, the credits and the preview. Kino reads them from chapter names such as "Opening",
  "Intro" or "End Credits". Only MKV files with named chapters have them.
- **Next episode.** At 80% of an episode the start of the next one is read into the cache, so it starts at once.
- **Titles.** Titles, posters and episodes come from TMDB. They are kept in `DATA_DIR`. As with Jellyfin, a
  film without a year or id that TMDB does not know is left out of the library.
- **Streams without a sign-in.** Pictures, streams and subtitles open without a token, because several
  apps send none there. Their addresses hold a random-looking id that only signed-in people ever see.
  Treat a copied stream address as a shared file.
- **No web player.** A browser shows a short page with the address. Watching needs an app.

After five wrong passwords, that name is locked for a minute.

### Backup

The videos are in Telegram. The library index and, with the built-in media server, the users, the watched
marks and the requests are on your disk, in `DATA_DIR/catalog.db` and `DATA_DIR/kino.db`. Once a day Kino
puts a copy of them in your library channel, and at once after a start when the last one is older than that.
It is on by default, and **Settings**, **Backup** turns it off. The last three stay there, and a copy above 49 MB is sent in parts.

On a new computer, finish the setup with the same channel. When a database is missing, Kino looks for the
newest backup in the channel and restores it before it starts. An existing database is never replaced. The
users keep their passwords. The first admin password is not shown any more after a restore; if you do not
have it, press **Change password** on the **Overview** page.

**A backup is not encrypted.** Everyone who can see the channel can open it: the user names and password
hashes, what each user watched, the requests, the list of your source channels and the paths of files you uploaded from this computer. A new Kino on the same
channel starts with these accounts. The bot tokens, the Telegram sessions and `.env` are not in a backup.

## Using a Jellyfin instead

Set `JELLYFIN_MANAGED=true` to let the program download the official Jellyfin 12.4 and run it privately.
Or set `JELLYFIN_URL` and `JELLYFIN_API_KEY` to use one you already run. Either one takes the place of the
built-in media server and has its own accounts and watched state. The rest of this section is about a
Jellyfin you already run.

1. Add `LIBRARY_DIR/Movies` as another folder of your existing Movies library and
   `LIBRARY_DIR/Shows` as another folder of your existing Shows library. A separate library hides
   these videos from the rest of your collection.
2. Create an API key under *Dashboard > API Keys* and put it in `JELLYFIN_API_KEY`, so new files
   get a runtime and codecs.
3. Turn off *Save subtitles into media folders* (`SaveSubtitlesWithMedia`) on both libraries.
   Otherwise a subtitle added to a season folder Jellyfin already read stays invisible until
   Jellyfin restarts. The managed server does this itself.
4. If Jellyfin runs in Docker, mount the library into the container and set `GATEWAY_PUBLIC_URL`
   to an address both the container and your clients can reach, such as the host's LAN address.
   `JELLYFIN_URL` is the address as seen from this service.

### Apps that find the server by themselves

Android TV, and other apps that search the network for a server, ask Jellyfin where it is and get
its own port (8096). They then talk to Jellyfin directly and skip this service. Streams still play,
but fixes made here do not reach the app. One of them is a Jellyfin 10.11 bug that gives external
subtitles a file path instead of an address: the app asks for a path that does not exist, the
subtitle never shows, and playback freezes for about 15 seconds on start and after every seek.

With your own Jellyfin, this service sets *Published Server URIs* to `all=` followed by
`GATEWAY_PUBLIC_URL` at startup, so these apps find this service instead. It does so only when
`GATEWAY_PUBLIC_URL` is not a loopback address and you have no `all=` entry of your own. If you
configure by hand, do the same in *Dashboard > Networking > Published Server URIs*:

```
all=http://192.168.1.20:8099
```

Then remove the server in the app and let it find the server again, because an app keeps the
address it saved earlier. You can also type the address `http://192.168.1.20:8099` into the app.
The managed Jellyfin answers no network searches, so it needs none of this.

## Opening it from another device

- **Same network:** open the address printed at startup, for example `http://192.168.1.20:8099`.
  A managed Jellyfin is only reached through this port.
- **Away from home:** install [Tailscale](https://tailscale.com) on the server and on the phone or
  laptop, then use the server's Tailscale address with port 8099. No extra setting is needed.
- **Public internet:** left off on purpose. Opening the port is your own decision.

## Settings reference

Every setting is explained inside [.env.example](.env.example). The ones you will touch most:

| Setting | Meaning |
|---|---|
| `TELEGRAM_API_ID`, `TELEGRAM_API_HASH` | Credentials from my.telegram.org |
| `TELEGRAM_CHANNEL_ID` | Channel link or id |
| `TELEGRAM_BOT_TOKENS` | Comma-separated bot tokens, all channel admins |
| `TELEGRAM_BOT_CONCURRENCY` | Parallel downloads per bot (default 4) |
| `GATEWAY_LISTEN` | The one port served (default `0.0.0.0:8099`) |
| `GATEWAY_PUBLIC_URL` | Needed only with your own Jellyfin |
| `KINO_ADMIN_USER`, `KINO_ADMIN_PASSWORD` | The first account (default `admin` with a random password) |
| `TMDB_API_KEY` | Your own TMDB v3 key or v4 read token, for posters, descriptions and trending. Empty uses the built-in key |
| `JELLYFIN_MANAGED` | `true` runs a private Jellyfin instead of the built-in media server |
| `JELLYFIN_URL`, `JELLYFIN_API_KEY` | Use a Jellyfin you already run |
| `LIBRARY_DIR`, `DATA_DIR` | Where photos, `.strm` files for an external Jellyfin, and the database, sessions, cache, Jellyfin and Seerr live. The setup sets both from the one folder you pick. Changing them later does not move existing files |
| `KINO_AUTOSTART` | `false` stops Kino from adding itself to the Windows start (default `true`) |
| `BOT_ALLOW` | Usernames or user ids that may send videos to the bots, besides the signed-in accounts |
| `CACHE_MAX_GB` | Block cache limit (default 4) |
| `CACHE_EXPIRE_DAYS` | Delete blocks unused for this many days (default 14, 0 keeps them) |
| `SYNC_INTERVAL_SECONDS` | How often to look for new channel messages (default 60) |
| `SUBTITLE_LANGUAGE` | Your language codes, the preferred one first: `fa` or `fa,en`. Empty turns subtitles off |
| `SUBTITLES_ONLINE` | Allow fetching from sub-plus.ir |
| `SHARE_SUBTITLES` | `true` posts found and translated subtitles under their videos in the shared library |
| `SEERR_MANAGED` | Turn on Seerr. It needs an external Jellyfin, and no Docker |
| `LOCAL_MEDIA_DIRS` | Folders of local videos you may upload to the channel, separated by `\|` |
| `LIBRARY_DIRS` | Folders of local videos that are played from this computer and never uploaded, separated by `\|` |

## How files are named

Names are parsed from the file name, then the caption. The result decides how a title is looked up:

| In the channel | Written to the library | Metadata comes from |
|---|---|---|
| `Dune.2021.mkv`, caption `tmdb 438631` | `Movies/Dune (2021) [tmdbid-438631]/...` | TMDB, exact match |
| `Heat.1995.1080p.mkv` | `Movies/Heat (1995)/Heat (1995) - 1080p.strm` | TMDB, by title and year |
| `Lost.S01E02.mkv` | `Shows/Lost/Season 01/Lost S01E02.strm` | TMDB, by title |
| `Family Trip.mp4` | `Movies/Family Trip/` with `movie.nfo` and `poster.jpg` | The caption and the Telegram thumbnail |

For exact matches, put a TMDB id or a themoviedb.org link in the caption. Without one, the server
guesses from the title and can pick the wrong entry.

TMDB numbers films and series separately, so prefer the link: `/movie/603` or
`/tv/1399/season/1/episode/2`. In a shared library, a series link with no season and episode is
rejected instead of being added as a film. So is an id given without a link (`tmdb 603` or `#tm_m_603`)
when its film disagrees with both the title and the year of the file; this second check needs the
built-in TMDB lookup and does not run with Jellyfin configured. Reply to the file with the full link
to add it.

If the first caption line is exactly `Title (Year)`, with or without a leading emoji, it replaces
the title and year from the file name. File names often carry site tags and channel handles, so
this line is the most reliable way to name a video.

Movies of one title with different resolutions become versions of a single item.

## Subtitles

Set `SUBTITLE_LANGUAGE` to your language code, or to several with commas between them, the preferred one
first: `fa,en`. If it is empty, subtitles are not handled. Adding or removing a language checks every file
again.

Each language is looked for on its own, so a film can get a subtitle in all of them. An app shows the most
preferred one it can get, and none when the sound is in a language you prefer more. Only the first language
that is not English is translated into, because each translation uses up some of your Gemini quota. An
external Jellyfin gets the first language only.

Tracks are identified from the first bytes of each file, without reading the whole file. Then the
first matching rule decides:

| The file | What happens |
|---|---|
| Has a track in your language, by tag, title or a sample of its text | Nothing more is needed |
| Is named or captioned as hardsubbed | No subtitle is added |
| Has audio in your language | No subtitle is added |
| Has a title in the script of your language | No subtitle is added |
| Anything else | A subtitle from sub-plus.ir is offered to the app |

Without `ffprobe` only the name and the caption are looked at. Set `SUBTITLES_ONLINE=false` to stop contacting sub-plus.ir, which receives
the title or IMDb id of these videos. That site offers 32 languages (Korean and Chinese are not
among them); online subtitles are off for a language it does not list.

Subtitle files you post to the channel are used first. A `.srt`, `.ass` or `.zip` belongs to a
video when it replies to that video, or when its name gives the same title and episode. The `.zip` of a
whole season, such as `Show.S01.zip`, serves each of its episodes. With an external
Jellyfin, post it **before** the video is first probed, because Jellyfin does not notice a later one
until it restarts.

### Favorites and requests

With the built-in media server you can also mark a favorite in the desktop app: open a film or series in
Explore. It works before the library has the title too, and apps show the mark once its files arrive.

For a title that is a favorite, or that somebody requested, Kino does more to find a subtitle. It also asks
OpenSubtitles and SubDL and searches the hashtag of the title on Telegram, when you set those up. If your language is found
nowhere and you have a Gemini key, an English subtitle is translated: one that came with the video when
there is one, because its times fit, and otherwise one from the internet. The one that came with the video can be a
file beside it, a file in the channel or a track inside it.

A video no subtitle was found for is looked at again within a few minutes after you mark or request its title.
As long as the title is wanted, that is repeated every day in the first 30 days after the video was posted, and
every week later on. When SubDL, Telegram or Gemini answers that its limit is reached, the repeated search rests for
an hour. All of this needs `SUBTITLES_ONLINE=true`. An external Jellyfin has no repeated search, and only English subtitles from the
internet are translated for it.

With the shared library, Kino can post what it found or translated under the video, so nobody else has to look for it.
It is off until you turn on **Post found and translated subtitles under their videos** on the **Shared library** page, or
set `SHARE_SUBTITLES=true`. With the built-in media server, players show a translated one as "Machine translation".

Subtitles are also shared between installations, without the shared library. On the **Subtitles** page, **Create channel**
makes a public channel with your signed-in Telegram account. Every subtitle Kino then finds on a site, translates, or
takes out of a video (in your languages) is posted there, and its link goes to the hashtag index under a tag such as
`#sub_tm_m_603_fa`. A machine translation has `_mt` in its tag. Before asking any subtitle site, Kino asks the index:
a subtitle somebody made wins over a machine one, and one posted for a file of the same size comes first. Looking up
needs a signed-in account but no channel, and stops with `HASHTAG_INDEX_BOT=off` or `SUBTITLES_ONLINE=false`.
**Remove** on the card only stops the posting. The channel stays on Telegram.

OpenSubtitles can tell which subtitle was made for exactly your file, so its times fit. It gets a small hash of the
video, made of its size and its first and last 64 KiB, and the TMDB id of the title. Its key goes on the Subtitles
page of the app, or in the settings file as `OPENSUBTITLES_API_KEY`. Searching is free. With a key alone the site allows about 5 downloads a day. When those are
used up, only the videos it has a subtitle for wait until the next day, and the others are searched as usual.

### Embedded subtitles

Apps play embedded subtitles from the file itself. Many also ask for one as a separate file, and
that would take a read of the whole video. To avoid it, the service does the work once per file:

1. It extracts the tracks in the background, one file at a time, at `SUBTITLE_EXTRACT_MB_PER_SEC`.
   It pauses while anything plays.
2. It posts the result to the channel as `jftg-subs-<message>-<document>.zip`, in reply to the video.
3. The built-in media server offers the tracks beside the video. An external Jellyfin gets them in
   its subtitle cache.

Without an external Jellyfin only text tracks are kept, not picture ones such as PGS.

If Jellyfin's cache or `DATA_DIR` is lost, the tracks come back from the channel without reading
any video. **Do not delete these archive messages**, or the file is read again. Deleting a video
also deletes its archive. When Jellyfin runs in Docker or on another machine, set
`JELLYFIN_DATA_DIR` to its data folder as seen from this service. Set
`SUBTITLE_EXTRACT_MB_PER_SEC=0` to turn this off.

### Rules

With the built-in media server, the **Rules** page of the app decides which files this is done for. There
are three actions: find a subtitle, translate an English one when none was found for a favorite or a request, and keep
the subtitles inside the video. A rule limits an action to films or series, or to some picture sizes, and
can leave out languages of the subtitles inside a video.

An action is done when at least one of its rules fits the file. Without rules of your own, everything is
done for every file. The settings above still count: without `SUBTITLE_LANGUAGE`, for example, no rule can
find a subtitle. A change applies to files that were not handled yet, and archives in the channel stay.

Which countries and picture sizes enter the library at all is set on the **Auto-add filter** page.

## Optional extras

### Requests

Kino has its own request queue, with nothing to install. In Fladder or Streamyfin, enter the address of
Kino as the Seerr address too and sign in with your Kino user. Requests from there and from the app are
searched on Telegram. It needs a signed-in Telegram account.

Kino follows a requested series. It asks TMDB once a day what is new, and searches for every episode of the
requested seasons that aired and is not in the library. In the app you pick the seasons, and with **Also
future seasons** the ones that come out later are added too. A series requested as a whole in a player gets
its future seasons as well. An episode that was in the library and is gone is not downloaded on its own, because
you may have removed it on purpose. **Get again** on the Explore page, or requesting the season again, brings
it back. Requests from before this version keep their seasons, and you turn on future seasons for each.

To decide what is searched, turn on **Approve requests of other users** on the Explore page of the app.
Requests of people who are not administrators then wait until you approve or decline them, there or in a
player that manages Seerr requests. New seasons of such a request wait too.

### Seerr

Seerr takes the place of the built-in requests and needs an [external Jellyfin](#using-a-jellyfin-instead). Set `SEERR_MANAGED=true`. Seerr opens at `/seerr/` and
is signed in to your Jellyfin (use the same user). It needs no Docker. A request is not fetched
by this program: it only starts the Telegram search described below, when that is turned on.

### Channels

A second, separate way to fill the library. Give the signed-in account other Telegram channels (a
public `@name`, or a numeric id such as `-1001234567890`; forward any message from the channel to
@id_bot or @getidsbot to learn the id). The account asks Telegram to forward the films and series
into your library channel without the author line. Telegram copies the file on its own servers,
so nothing is downloaded here and no disk is used.

The first check reaches back as far as you choose (a day up to all history); later checks only
look at new posts. You can set the check interval, shortest video, smallest and largest file,
words to skip or require, a daily cap and a pause between groups. A channel whose owner forbids
copying is shown as such and left alone. A private channel works only if the signed-in account is
already a member.

### News channels

Some channels never post the file. The post is a bot link such as `https://t.me/SomeBot?start=…`.
Add those on the same tab, under **News channels**. They use the Telegram account that is already
signed in, so there is no second login.

On each check the account reads new posts and sends each bot link to
[telegram-file-resolver](https://github.com/Aryan-mor/telegram-file-resolver), which runs inside
this program and waits for the video. A file that passes the same rules as a direct copy is
forwarded into the library channel. The indexer then adds it like any other post.

### Telegram search and trending

With a signed-in account the program looks up wanted titles by their hashtag (`#tm_m_<tmdb>` for a
film, `#tm_tv_<tmdb>_<s>_<e>` for an episode) and copies a matching file into the library. There is
no approval queue. A file is copied only if it passes verification, and sources earn trust.

The hashtag may end with the languages of that copy. The audio language comes first, then the
subtitle language, both lower-case ISO 639-1 codes where a two-letter code exists:

- `#tm_tv_322280_1_6_en_fa` — English audio, Persian subtitles
- `#tm_tv_322280_1_6_en` — audio known, no subtitles
- `#tm_tv_322280_1_6_none_fa` — subtitles known, audio language unknown (`none` fills the audio slot)
- `#tm_tv_322280_1_6` — neither known (the original form)

A film uses the same tail on `#tm_m_<tmdb>`. Any of these is the same title. A search for
`#tm_tv_231751` accepts `#tm_tv_231751_1_6_en_fa` and does not accept a series whose id only starts
with those digits, such as `#tm_tv_2317`.

**Verification.** The hashtag's title, ignoring the language suffix, must be the wanted one. The file must not be a sample or
trailer (shortest running time and smallest size). A film must run about as long as TMDB says. A
`jftg:` signature, when present, must be valid and agree with the title; a bad signature rejects
the file. A forged line never counts against the key it names.

**Trust.** Each accepted file gives one point to its channel and to its signer key, and the search
prefers higher-trust channels and keys. The first accepted file from a channel makes the account
read that channel's other videos and document-videos and verify them then. When
`TELEGRAM_SEARCH_PROMOTE_AT` of them pass, the channel is added to the direct file channels
(marked as discovered, with the reason). A discovered channel that is banned, forbids copying, or
has not given a file for 21 days is removed when a new one needs its place, up to
`TELEGRAM_SEARCH_MAX_DISCOVERED`. A channel a person added is left alone. A channel or key whose
files fail repeatedly, and more often than they pass, goes on a denylist. Points, the denylist and
what was already tried survive a restart. Title searches run one at a time and back off when
Telegram asks for a wait.

**Hashtag index (on with the library bots).** Telegram's own search only finds posts in
chats the account has joined. [telegram-hashtag-index](https://github.com/Aryan-mor/telegram-hashtag-index)
is a small bot that keeps links to public posts under hashtags. `HASHTAG_INDEX_BOT` defaults to
`tgHashtagIndexBot`. A library bot sends the links and the queries. The signed-in account only opens
the posts the index returns. Set the variable to `off` to stop it.

- every subtitle posted to your shared subtitle channel, and every post this library copies into a
  **public mirror**, is handed to the index with its
  hashtag (a durable queue, 25 links a minute, nothing is sent twice);
- every title search, from Seerr requests and from trending, asks the index first
  (`#tm_m_<tmdb>`, `#tm_m_<tmdb>_*` or `#tm_tv_<tmdb>_*`, which also cover a language suffix). That
  is where a new direct channel is found. When the index has nothing, the account searches the
  chats it already has, once. Hits go through the same verification. Posts in this library's own
  mirrors are skipped.
- for every request in Kino's own queue that may still get files, series with episodes to come included, one library bot
  subscribes to its hashtag (at most 500, a few a minute) and unsubscribes once it is filled. With
  later seasons on, it subscribes again when such a season airs. When the index announces a file, the title is searched at once; the file is verified like
  any other, and the schedule still searches if an announcement is missed.
- for every subtitle that a wanted title still lacks, the same bot subscribes to its `#sub_tm_` hashtag, one per film and
  language and one per series and language. An announced subtitle is looked for at once, and the subscription ends once
  the video has one. Requested titles and missing subtitles share the 500: the titles come first, and the subtitles keep
  room for up to 100. This needs the built-in media server and a signed-in account.

Once a day each mirror also gets a small signed list of its files. A Kino that adds the mirror as a direct file
channel reads it, so it does not page through the whole history and asks only for what it has not copied yet.
Copying itself goes at the same pace.

A mirror channel that Telegram bans is replaced: a new channel is created with the same bot and
the same parts, and the library is copied there. A public mirror gets a new public name. Another
ban within six hours is recorded and does not create a further channel.

**Trending (off by default).** With `TRENDING_SEARCH=true`, the top of TMDB's
daily trending list is searched once a day. Titles not released yet are skipped and looked at again
on a later day. The content filter applies to trending only, never to Seerr requests: adult-flagged
and erotic titles are dropped unless `TRENDING_ALLOW_ADULT=true`, and only titles with a genre in
`TRENDING_GENRES` (default: the popular genres, including Action) and none in
`TRENDING_EXCLUDE_GENRES` are kept. Genre names are TMDB's English names, separated by commas.

| Setting | Default | Meaning |
| --- | --- | --- |
| `TELEGRAM_SEARCH_MIN_MINUTES` | 10 | Shortest running time accepted (0 = off) |
| `TELEGRAM_SEARCH_MIN_MB` | 50 | Smallest file accepted (0 = off) |
| `TELEGRAM_SEARCH_RUNTIME_TOLERANCE_PCT` | 25 | Allowed difference from a film's TMDB runtime (0 = off) |
| `TELEGRAM_SEARCH_PROMOTE_AT` | 10 | Verified videos in a channel, counted when the first file is found, that make it a direct file channel |
| `TELEGRAM_SEARCH_MAX_DISCOVERED` | 50 | Most channels the search may add (0 = never add) |
| `TELEGRAM_SEARCH_DENY_AFTER` | 3 | Failed files before a channel or key is denylisted |
| `HASHTAG_INDEX_BOT` | `tgHashtagIndexBot` | Hashtag index bot. A library bot talks to it. `off` disables it |
| `CHANNEL_INDEX_BOT` | `tgChannelIndexBot` | Channel index bot. Same switch. Direct and News can auto-add: one page a day, and the new channels it announces to a library bot |
| `TRENDING_SEARCH` | false | Search TMDB trending once a day |
| `TMDB_API_KEY` | empty | Your own TMDB v3 key or v4 read token. Empty uses the built-in key |
| `TRENDING_ALLOW_ADULT` | false | Let adult-flagged titles through |
| `TRENDING_GENRES` / `TRENDING_EXCLUDE_GENRES` | popular genres / empty | Genre include and exclude lists |
| `TRENDING_MAX_PER_DAY` | 10 | Most trending titles searched per day |

### Local media

Set `LOCAL_MEDIA_DIRS` or add folders in the app. It lists your videos as films and series,
uploads the ones you pick to the channel, and can delete the local copy once the channel holds it
and it was read back from there. Reading it back needs `ffprobe` or an external Jellyfin. Nothing is uploaded or deleted until you press a button.

### Play from this computer

Set `LIBRARY_DIRS` or add folders in the app under **Play from this computer**. The videos in them are in your
library like the ones in the channel, but they stay where they are: nothing is uploaded, and they can be played
only while this computer is on. Kino looks for changes every ten minutes. It needs the built-in media server.

A subtitle file beside a video is offered with it when it has the same name: `Film.srt`, `Film.fa.srt` or
`Film.fa.forced.srt` for `Film.mkv`, also as `.ass`, `.ssa` or `.vtt`. Without a language in the name, the text tells
it. A new file is there the next time you press play. Kino looks online only for languages that no such file has.

Local media, above, is the other way round: it moves videos into your channel.

## Commands

| Command | Purpose |
|---|---|
| `kino` or `kino serve` | Index the channel and serve everything |
| `kino check` | Verify bots, channel, gateway and media server. Changes nothing |
| `kino bench [-bots N]` | Measure download speed |
| `kino autostart` | Windows: start Kino with the computer, before anybody signs in. Asks for administrator rights once |

These manage a Kino that already runs on this computer, and need its built-in media server:

| Command | Purpose |
|---|---|
| `kino users` | List the accounts. `add NAME [--admin]`, `password NAME` and `remove NAME` change them |
| `kino library [TEXT]` | List the films and series, or those with a text in the name |
| `kino request` | List the requests. `find TEXT` shows the TMDB number of a title, `add movie NUMBER` and `add series NUMBER [--seasons 1,2]` request it, `approve ID` and `decline ID` answer one that waits |
| `kino rules` | List the [rules](#rules). `save FILE` replaces them with a file in the form of `kino rules --json`, and `reset` brings the built-in ones back |
| `kino mcp` | Let an [AI app](#ai-apps-mcp) use Kino |

Run them in the folder of the settings file, or name it: `kino -env C:\path\to\.env users`. `--json` prints the
answer as JSON for scripts. A password is asked for, or read from the first line of the input. It is never part
of the command.

Global flags: `-env <path>` for the settings file, `-v` for debug logs.

## AI apps (MCP)

`kino mcp` is a server for the [Model Context Protocol](https://modelcontextprotocol.io). With it an AI app such
as Claude Desktop can search your library, show what is missing of a series, request a title and see how a
request stands. For an administrator it also shows the status of the server and changes the [rules](#rules).

1. Sign in once: run `kino mcp login`. It shows a code. Type it in the Kino app under **Users**, at **Sign in with
   a code**, and pick the account. For a Kino on another computer, add `-url http://ADDRESS:8099`.
2. Add Kino to the settings of the AI app. For most of them it looks like this, with the path to your `kino`:

```json
{
  "mcpServers": {
    "kino": { "command": "C:\\path\\to\\kino.exe", "args": ["mcp"] }
  }
}
```

The AI app can do what that account can do and no more. Requests of an account that is not an administrator wait
for approval when approval is on. The sign-in is kept in `kino/mcp.json` in your settings folder (`%AppData%` on
Windows, `~/.config` on Linux). `kino mcp logout` ends it.

## Limits

- A video is one Telegram message, so its size is capped by Telegram's upload limit. Files split
  across several messages are not joined.
- A subtitle file in the channel that is not a reply is found by its name alone. If its title is spelled
  differently from the name of the video, reply to the video with it.
- Episodes are grouped by the parsed title, year and TMDB id. If those differ between episodes of
  one show, each difference becomes a separate show folder.
- `PlaybackInfo` exposes the stream URL, including its token, to Jellyfin users and clients, and
  Jellyfin writes it to its logs. Treat that token as shared with everyone who can use your server.
  To change it, delete `DATA_DIR/gateway.token` and restart the service.
- Skip intro does not work for MP4 files, or for MKV files whose chapters only have numbers.
- There is no transcoding. The app has to be able to play the file.
- An external Jellyfin gets subtitles in one language.
- A subtitle added to an item Jellyfin has already probed appears only after Jellyfin restarts.
- **Do not edit or touch `.strm` files.** A changed modification time makes Jellyfin delete the
  extracted subtitles of that item until it restarts.
- Picture subtitles such as PGS are extracted for an external Jellyfin only. An app plays them from the video itself.
- On Windows the service waits for a sign-in after a reboot, unless you ran `kino autostart` once.
- Jellyfin reports the size of the `.strm` file, not the video, as the media source size.
- Bots cannot read channel history, so ids are walked in order. A run of more than 2000 deleted
  messages at the end of the channel hides whatever follows it until a newer message appears
  within reach.
- Use only one browser tab when testing playback. Extra tabs share one session and make seeking
  look broken.

## Development

```shell
go test -race ./...
go test -tags e2e -v -timeout 15m ./test/e2e
```

The end-to-end test needs Docker and ffmpeg. It runs a real Jellyfin against the real service,
with only Telegram replaced by a fake that counts reads.

The desktop app is an Electron and React project in [`desktop/`](desktop). It needs Node 24 and pnpm.
From the project folder:

| Command | What it does |
|---|---|
| `pnpm run setup` | Installs the packages of the app once |
| `pnpm desktop:mock` | Opens the app against made-up data. No service or Telegram account is touched |
| `pnpm dev` | Windows: builds and starts the dev service, then opens the app with a green icon (`pnpm dev:shortcut` puts it on the desktop) |
| `pnpm desktop:dev` | Opens only the app, against the dev service |
| `pnpm desktop:package` | Builds the installer for this system into `desktop/dist` |
| `pnpm run restart` | Windows: builds the dev service, stops the running one and starts the new one hidden. Its log is `.dev/data/kino.log`. `pnpm dev:stop` only stops it |
| `pnpm run check` | Checks and tests the app, then runs `go vet` and `go test` |

The dev service is separate from an installed Kino, so both can run at once. It lives in `.dev`, listens on
`127.0.0.1:8100` and has its own settings, library and Telegram sign-in. Use another Telegram account there:
two copies with the same bots and channel disturb each other. To reach it from a phone or TV, set
`GATEWAY_LISTEN=0.0.0.0:8100` in `.dev/.env`. On Linux and macOS, start a service yourself and name it in
`KINO_SERVICE_URL`.

See [docs/architecture.md](docs/architecture.md) for the design and the measured Jellyfin
behaviour.

## Contributing

Feel free to contribute! Bug fixes, ideas and pull requests are all welcome. Please read
[CONTRIBUTING.md](CONTRIBUTING.md) and follow the
[Code of Conduct](CODE_OF_CONDUCT.md). Bug reports and feature requests go in
[GitHub Issues](https://github.com/Aryan-mor/kino/issues).

## Security

Please do not report vulnerabilities in public issues. See [SECURITY.md](SECURITY.md).

## Legal and acceptable use

kino is open source software that you run yourself. The project does not host, store,
index or distribute any media, and it does not operate any service. Everything runs on your own
computer, with your own Telegram account and bots.

- Use it only for media you own or have the right to use, such as your own recordings and
  backups, and content you are licensed to store and watch.
- You are responsible for what you store, forward or play, and for following the laws where you
  live and Telegram's [Terms of Service](https://telegram.org/tos) and
  [API Terms](https://core.telegram.org/api/terms).
- Features that search or forward from other Telegram channels only reach what those channels
  already publish. The project does not check or endorse that content.
- The software is provided as is, without warranty. See [LICENSE](LICENSE).

### Telegram account warning

Telegram can limit or ban accounts that automate uploads, forwards or logins. Sign in with a
spare account, not your main one, and expect that it could be restricted. The session file is not
encrypted and gives full access to the account.

## License

kino is free software, licensed under the
[GNU General Public License v3.0](LICENSE).

This project is not affiliated with Jellyfin or Telegram.

## Thanks

News channels and inbox bot links open with [telegram-file-resolver](https://github.com/Aryan-mor/telegram-file-resolver),
which runs inside this program.

