package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Aryan-mor/kino/internal/actlog"
	"github.com/Aryan-mor/kino/internal/autoupload"
	"github.com/Aryan-mor/kino/internal/blockstore"
	"github.com/Aryan-mor/kino/internal/cachepanel"
	"github.com/Aryan-mor/kino/internal/catalog"
	"github.com/Aryan-mor/kino/internal/chanindex"
	"github.com/Aryan-mor/kino/internal/config"
	"github.com/Aryan-mor/kino/internal/fileid"
	"github.com/Aryan-mor/kino/internal/front"
	"github.com/Aryan-mor/kino/internal/gateway"
	"github.com/Aryan-mor/kino/internal/hold"
	"github.com/Aryan-mor/kino/internal/home"
	"github.com/Aryan-mor/kino/internal/indexer"
	"github.com/Aryan-mor/kino/internal/indexqual"
	"github.com/Aryan-mor/kino/internal/intake"
	"github.com/Aryan-mor/kino/internal/jellyfin"
	"github.com/Aryan-mor/kino/internal/lang"
	"github.com/Aryan-mor/kino/internal/library"
	"github.com/Aryan-mor/kino/internal/localmedia"
	"github.com/Aryan-mor/kino/internal/localplay"
	"github.com/Aryan-mor/kino/internal/managed"
	"github.com/Aryan-mor/kino/internal/media"
	"github.com/Aryan-mor/kino/internal/mirror"
	"github.com/Aryan-mor/kino/internal/naming"
	"github.com/Aryan-mor/kino/internal/newsfeed"
	"github.com/Aryan-mor/kino/internal/panel"
	"github.com/Aryan-mor/kino/internal/prepare"
	"github.com/Aryan-mor/kino/internal/rules"
	"github.com/Aryan-mor/kino/internal/seerr"
	"github.com/Aryan-mor/kino/internal/setup"
	"github.com/Aryan-mor/kino/internal/share"
	"github.com/Aryan-mor/kino/internal/sign"
	"github.com/Aryan-mor/kino/internal/storage"
	"github.com/Aryan-mor/kino/internal/subarchive"
	"github.com/Aryan-mor/kino/internal/subtitles"
	"github.com/Aryan-mor/kino/internal/tgpool"
	"github.com/Aryan-mor/kino/internal/tgsearch"
	"github.com/Aryan-mor/kino/internal/tgsetup"
	"github.com/Aryan-mor/kino/internal/tgsource"
	"github.com/Aryan-mor/kino/internal/tguser"
	"github.com/Aryan-mor/kino/internal/tmdb"
	"github.com/Aryan-mor/kino/internal/version"

	"github.com/gotd/td/tg"
)

const (
	reconcileEvery = time.Hour
	startupTimeout = 2 * time.Minute
	archiveIdle    = time.Minute
	// managedPort is where a private Jellyfin listens, on loopback only.
	managedPort         = 18096
	managedStartTimeout = 5 * time.Minute
)

// serve is the whole program: one port that first shows the setup page if there are no settings,
// then prepares everything, then serves the media server and the streams.
func serve(ctx context.Context, cfg config.Config, envPath string, log *slog.Logger) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	restartStop = stop
	wizard, err := setup.New(envPath, verifyTelegram(cfg.DataDir, log))
	if err != nil {
		return err
	}
	wizard.AutoFilter = autoFilter(envPath)
	wizard.DataDir = cfg.DataDir
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		// The page asks for one folder. By default that is the one that already holds data.
		wizard.DefaultFolder = filepath.Dir(abs)
		wizard.DataDir = abs
	}
	firstSetup := cfg.NeedsSetup()
	wizard.First = firstSetup
	var entry front.Switch
	entry.Set(wizard.Waiting())
	srv := &http.Server{Addr: cfg.GatewayListen, Handler: &entry, ReadHeaderTimeout: 15 * time.Second}
	srvErr := make(chan error, 1)
	go func() { srvErr <- srv.ListenAndServe() }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	if firstSetup {
		fmt.Printf("\nOpen the Kino app to finish the setup.\n")
		fmt.Printf("On another computer, connect the app to this address with this code:\n")
		for _, a := range reachableAddresses(cfg.GatewayListen) {
			fmt.Printf("    %s\n", a)
		}
		fmt.Printf("    code %s\n\n", wizard.Code())
		watchSetup(wizard)
		wizard.SetStatus(setup.Status{Stage: "Waiting for you in the app"})
		auto := newAutoSetup(ctx, filepath.Join(cfg.DataDir, "users"), log)
		wizard.SetAuto(auto)
		wizard.Discover = setupDiscover(auto, log)

		select {
		case <-wizard.Saved():
		case err := <-srvErr:
			return fmt.Errorf("cannot serve on %s: %w", cfg.GatewayListen, err)
		case <-ctx.Done():
			return nil
		}
		// The account the page signed in stays saved. It is released first, so the service can
		// connect the same session.
		wizard.StopAuto()
		pickedFrom := cfg.DataDir
		if cfg, err = config.Reload(envPath); err != nil {
			return err
		}
		// The sign-in made on the page was kept in the old folder. The person may have picked another.
		if err := moveSetupFiles(pickedFrom, cfg.DataDir, log); err != nil {
			return fmt.Errorf("move the sign-in to %s: %w", cfg.DataDir, err)
		}
	}
	err = run(ctx, cfg, envPath, wizard, &entry, srvErr, log, firstSetup)
	if err != nil {
		wizard.SetStatus(setup.Status{Stage: "Could not start", Error: err.Error()})
	}
	return err
}

func run(ctx context.Context, cfg config.Config, envPath string, wizard *setup.Wizard, entry *front.Switch, srvErr <-chan error, log *slog.Logger, setupConsole bool) error {
	// Cancelled on every return, including a failed start. Otherwise the process exits and the
	// Jellyfin child keeps the port.
	ctx, stopChildren := context.WithCancel(ctx)
	var child sync.WaitGroup
	var serverDone chan struct{}
	armDone := func() {
		if serverDone != nil {
			return
		}
		serverDone = make(chan struct{})
		go func() {
			child.Wait()
			close(serverDone)
		}()
	}
	defer func() {
		stopChildren()
		if serverDone != nil {
			<-serverDone
		}
	}()

	if err := cfg.ValidateServe(); err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return err
	}
	if gate, err := hold.Open(cfg.DataDir); err != nil {
		return fmt.Errorf("pause switch: %w", err)
	} else {
		hold.Use(gate)
		if gate.Paused() {
			log.Info("automatic work is paused")
		}
	}
	token, err := cfg.EnsureGatewayToken()
	if err != nil {
		return fmt.Errorf("gateway token: %w", err)
	}

	store, err := blockstore.Open(filepath.Join(cfg.DataDir, "cache"), cfg.CacheBytes)
	if err != nil {
		return fmt.Errorf("open cache: %w", err)
	}
	store.SetLimits(cfg.CacheBytes, cfg.CacheExpire)
	go sweepCache(ctx, store, log)

	streamBase := cfg.GatewayPublicURL
	if streamBase == "" {
		streamBase = cfg.LoopbackURL()
	}
	lib := library.New(cfg.LibraryDir, streamBase, token, cfg.ChannelID)
	if err := lib.Prepare(); err != nil {
		return fmt.Errorf("prepare library: %w", err)
	}

	wizard.SetStatus(setup.Status{Stage: "Connecting to Telegram", Percent: 2})
	pool, err := newPool(cfg, cfg.BotTokens, log)
	if err != nil {
		return err
	}
	pool.Start(ctx)
	journal, jerr := actlog.Open(filepath.Join(cfg.DataDir, "activity.db"))
	if jerr != nil {
		log.Warn("activity log is off", "err", jerr)
	} else {
		defer journal.Close()
		pool.SetJournal(journal)
	}
	if err := waitForBots(ctx, pool, log); err != nil {
		return err
	}
	wizard.Logf("Telegram is connected")

	// A new computer gets the databases of the old one here, before any of them is opened.
	restored, err := restoreBackup(ctx, cfg, pool, wizard, log)
	if err != nil {
		return fmt.Errorf("restore the backup: %w", err)
	}
	cat, err := catalog.Open(catalogFile(cfg))
	if err != nil {
		return fmt.Errorf("open catalog: %w", err)
	}
	defer cat.Close()
	if err := checkChannelUnchanged(ctx, cat, cfg.ChannelID); err != nil {
		return err
	}
	if cfg.Standalone() {
		lib.WithoutStrm(folderUsed(ctx, cat))
	}

	// Seerr's download, unpacking and first start do not need Jellyfin, so they run beside it. The panel
	// does not wait for them: /seerr/ shows how far Seerr is until it is ready.
	var seerrTarget *url.URL
	var seerrState func() front.SeerrState
	var jellyfinForSeerr chan jellyfinReady
	if cfg.SeerrManaged {
		if seerrTarget, err = url.Parse((&seerr.Server{}).URL()); err != nil {
			return err
		}
		progress := &seerrProgress{}
		seerrState = progress.State
		jellyfinForSeerr = make(chan jellyfinReady, 1)
		child.Add(1)
		go func() {
			defer child.Done()
			runSeerr(ctx, cfg, wizard, log, progress, &child, jellyfinForSeerr)
		}()
		armDone()
	}

	var creds managed.Credentials
	if cfg.JellyfinManaged {
		server, c, err := startManaged(ctx, cfg, wizard, log)
		if err != nil {
			return err
		}
		creds = c
		cfg.JellyfinURL, cfg.JellyfinAPIKey = server.URL(), c.APIKey
		cfg.JellyfinDataDir = server.DataDir
		cfg.FFprobePath = server.Paths.FFprobe
		server.Prepare()
		child.Add(1)
		go func() {
			defer child.Done()
			server.Run(ctx)
		}()
		armDone()
		wizard.SetStatus(setup.Status{Stage: "Starting Jellyfin", Percent: 45, Detail: "The first start builds its database and can take a minute or two."})
		if err := server.WaitReady(ctx, managedStartTimeout); err != nil {
			return err
		}
		wizard.Logf("Jellyfin is running")
		wizard.SetStatus(setup.Status{Stage: "Setting up Jellyfin", Percent: 50, Detail: "Creating the libraries and the admin user."})
		if creds, err = finishManaged(ctx, cfg, server); err != nil {
			return err
		}
		wizard.Logf("Jellyfin is set up")
		cfg.JellyfinAPIKey = creds.APIKey
	}

	if jellyfinForSeerr != nil {
		jellyfinForSeerr <- jellyfinReady{cfg: cfg, creds: creds}
	}

	var homeCat *catalog.Catalog
	var homeIdx *indexer.Indexer
	if cfg.HomeChannelID != 0 {
		homeCat, err = catalog.Open(filepath.Join(cfg.DataDir, "home.db"))
		if err != nil {
			return fmt.Errorf("open home catalog: %w", err)
		}
		defer homeCat.Close()
		if err := checkChannelUnchanged(ctx, homeCat, cfg.HomeChannelID); err != nil {
			return err
		}
		homeLib := library.New(cfg.LibraryDir, streamBase, token, cfg.HomeChannelID)
		if cfg.Standalone() {
			homeLib.WithoutStrm(folderUsed(ctx, homeCat))
		}
		homeIdx = indexer.New(home.Reader{Pool: pool, Channel: cfg.HomeChannelID}, homeCat, homeLib, store, log)
		homeIdx.SetPersonal()
	}

	engine := gateway.NewEngine(store, pool, log)
	// While a film plays, a few bots only read for it, so other work cannot slow it or use up its flood limit.
	pool.SetPlaying(engine.Playing)
	streaming := gateway.Options{
		Token:         token,
		ChannelID:     cfg.ChannelID,
		HomeChannelID: cfg.HomeChannelID,
		HomeFiles:     homeCat,
		Readahead:     cfg.ReadaheadBlocks,

		BackgroundBytesPerSecond: cfg.ExtractBytesPerSecond,
		Live: func(ctx context.Context, messageID int) (media.File, error) {
			msgs, err := pool.Messages(ctx, []int{messageID})
			if err != nil {
				return media.File{}, err
			}
			if len(msgs) == 0 || msgs[0].File == nil {
				return media.File{}, catalog.ErrNotFound
			}
			return *msgs[0].File, nil
		},
	}
	var played *localplay.Service
	if cfg.Standalone() {
		if played, err = openPlayed(ctx, cfg, envPath, log); err != nil {
			return err
		}
		defer played.Cat.Close()
		streaming.LocalFiles, streaming.Backends = played.Cat, map[string]storage.Backend{localplay.Name: played.Files}
	} else if len(cfg.LibraryDirs) > 0 {
		log.Warn("LIBRARY_DIRS is ignored with an external Jellyfin, add the folders there instead")
	}
	gw := gateway.Handler(engine, cat, streaming, log)
	var own *builtin
	if cfg.Standalone() {
		if own, err = openBuiltin(ctx, cfg, cat, homeCat, played, pool, gateway.NewFileServer(engine, streaming, log), log); err != nil {
			return err
		}
		defer own.store.Close()
		creds = own.credentials()
	}
	users := startUsers(ctx, cfg, log)
	if users != nil {
		users.TurnedDown = cat.InboxRefused
	}
	if journal != nil && users != nil {
		users.SetJournal(journal)
	}
	backups, err := openBackup(cfg, cat, own, pool, restored, log)
	if err != nil {
		return err
	}
	personal := startHome(cfg, envPath, cat, users, log)
	accounts := newAccountControl(cfg, envPath, users)
	local := startLocal(cfg, envPath, cat, pool, users, log)
	sources := startSources(cfg, envPath, cat, users, log)
	news, resolver, turn := startNews(ctx, cfg, cat, users, sources, log)
	allowBotTalk(ctx, pool, users, cat, []string{cfg.HashtagIndexBot, cfg.ChannelIndexBot}, log)
	allowBotInline(ctx, pool, users, cat, log)
	tagIndex := startHashIndex(ctx, cfg, cat, pool, users, log)
	channelIndex := startChannelIndex(ctx, cfg, cat, pool, sources, news, users, log)
	var asked *requestQueue
	cached := &cachepanel.Panel{Store: store, Catalogs: []cachepanel.Catalog{cat}, EnvPath: envPath}
	if homeCat != nil {
		cached.Catalogs = append(cached.Catalogs, homeCat)
	}
	requests := mounters{cached, backups}
	if own != nil {
		asked, requests = own.asked, append(requests, own.panel(cfg, store, token, log))
	}
	search := startSearch(cfg, envPath, cat, sources, users, tagIndex, news, asked, log)
	if own != nil {
		own.picks.search = search
		search.Shelf = own.picks
	}
	if seerrTarget != nil {
		key, err := seerr.EnsureAPIKey(filepath.Join(cfg.DataDir, "seerr"))
		if err != nil {
			log.Warn("Seerr library scan is off", "err", err)
		} else {
			search.Scan = seerrScan(seerrTarget.String(), key, log)
		}
	}
	// The preparer is made here, because the index is told which subtitles its files are missing.
	var mine ownFiles
	var subtitled []*prepare.Worker
	if own != nil {
		if mine, err = own.preparer(ctx, cfg, envPath, cat, pool, users, engine, lib, log); err != nil {
			return err
		}
		channel := mine.retrier()
		local := *channel
		local.Catalog = played.Cat
		subtitled = []*prepare.Worker{channel, &local}
	}
	watchTags(ctx, cfg, cat, pool, users, asked, search, subtitled, log)
	go search.Run(ctx)
	// A failed group setup must not stop playback. The library then runs as a plain channel, and
	// the panel shows what went wrong.
	hub := newGroupHub(ctx, log, cfg.SignedLibrary, func(ctx context.Context) (*intake.Service, error) {
		svc, err := openGroup(ctx, cfg, envPath, pool, cat, users, sources, news, lib, log)
		if svc != nil {
			svc.Refused = search.FileRefused
		}
		if svc != nil && own != nil {
			svc.Extracts = func(f media.File) bool { return own.rules.Wants(rules.ExtractSubtitles, f) }
		}
		return svc, err
	})
	options := front.Options{
		Gateway: gw,
		Setup:   wizard.Handler(),
		Panel: settingsPanel(envPath, cfg.DataDir, wizard, pool, cat, cfg.ChannelID, cfg.HomeChannelID, cfg.GatewayListen, log, seerrTarget != nil, accounts, users, local, personal, sources, news, hub, journal, channelIndex, requests,
			func() []panel.Account {
				if own != nil {
					return signInDetails(cfg, own.credentials(), false)
				}
				return signInDetails(cfg, creds, seerrTarget != nil)
			}),
		StreamBase: streamBase,
		Seerr:      seerrTarget,
		SeerrState: seerrState,
	}
	if cfg.JellyfinURL != "" {
		target, err := url.Parse(cfg.JellyfinURL)
		if err != nil {
			return fmt.Errorf("JELLYFIN_URL: %w", err)
		}
		options.Jellyfin = target
	}
	if own != nil {
		options.API, options.Requests = own.api, own.queue.Handler()
		options.Admin = own.admin(cfg, store, func() []panel.LiveBot { return liveBots(pool, users, cat) })
	}
	entry.Set(front.Handler(options))
	go local.Run(ctx)
	go personal.Run(ctx)
	// After a restore the library is behind the channel until the first sync, and copying from other
	// channels before that would post files the channel already has.
	synced := make(chan struct{})
	if sources != nil {
		go afterSync(ctx, restored != nil, synced, sources.Run)
	}
	if news != nil {
		go afterSync(ctx, restored != nil, synced, news.Run)
	}
	var direct directOnboard
	if sources != nil {
		direct = sources
	}
	var newsPick newsOnboard
	if news != nil {
		newsPick = news
	}
	applyOnboardingSources(ctx, cfg.DataDir, direct, newsPick, users, log)
	platformKey, err := sign.LoadOrCreate(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("library key: %w", err)
	}
	go (&mirror.Service{
		Cat: cat, Copy: pool.CopyToMirror, Log: log, Settings: envPath,
		Indexes:   &mirror.Indexes{Channels: pool, Key: platformKey},
		Width:     pool.ReadyCount,
		ReadyOnly: func() bool { return hub.Get() != nil },
		Replace: func(ctx context.Context, m catalog.Mirror) error {
			if users == nil {
				return errors.New("sign in a Telegram account before a banned mirror can be replaced")
			}
			return replaceBannedMirror(ctx, cat, pool, users, cfg.ChannelID, m, log)
		},
	}).Run(ctx)
	if g := hub.Get(); g != nil {
		go g.Run(ctx)
	}
	go version.RunAuto(ctx, version.Auto{
		Enabled: func() bool {
			fresh, err := config.Reload(envPath)
			if err != nil {
				return cfg.AutoUpdate
			}
			return fresh.AutoUpdate
		},
		Playing: engine.Playing,
		Apply: func(ctx context.Context) error {
			if err := version.Install(ctx); err != nil {
				return err
			}
			return scheduleRestart(restartStop)
		},
		Log: log,
	})
	log.Info("serving", "addr", cfg.GatewayListen)

	var prober *jellyfin.Prober
	var files preparer
	hub.share = cfg.ShareSubtitles
	public := subtitlePoster(cat, pool, log)
	share := shareBoth(sharedSubtitles(cfg, cat, pool, hub, log), public)
	// describe says which title a video is, for the tracks taken out of it.
	var describe func(context.Context, media.File, jellyfin.Located, string) subtitles.Meta
	if own != nil {
		files = mine
		mine.worker.Share = share
		describe = func(ctx context.Context, f media.File, _ jellyfin.Located, _ string) subtitles.Meta {
			return mine.worker.Meta(ctx, f)
		}
		go mine.runPlayed(ctx, played, streamBase, token, shareBoth(nil, public), log)
		go retrySubtitles(ctx, mine.retrier(), log)
		go own.refreshMetadata(ctx, log)
		go own.answerSearches(ctx, cfg.GatewayListen, log)
	}
	if cfg.JellyfinEnabled() {
		if !cfg.JellyfinManaged {
			publishAddress(ctx, cfg, log)
		}
		jf := jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)
		if homeDir, err := filepath.Abs(filepath.Join(cfg.LibraryDir, "Home")); err == nil {
			hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := jf.EnsureCollection(hctx, "Home Videos and Photos", "homevideos", homeDir); err != nil && ctx.Err() == nil {
				log.Warn("home library was not created", "err", err)
			}
			cancel()
		}
		prober = jellyfin.NewProber(jf, cat, engine, log)
		prober.Settings = envPath
		prober.StreamURL = lib.StreamURL
		prober.Share = share
		describe = func(ctx context.Context, f media.File, m jellyfin.Located, userID string) subtitles.Meta {
			return prober.Meta(ctx, f, m.Item, userID)
		}
		if err := setupSubtitles(ctx, cfg, cat, pool, users, prober, log); err != nil {
			return err
		}
		files = prober
	}

	setupMirror(ctx, cfg, envPath, cat, pool, users, wizard, log)

	addresses := reachableAddresses(cfg.GatewayListen)
	wizard.Logf("Everything is ready")
	wizard.SetStatus(setup.Status{Ready: true, URLs: addresses, User: creds.User, Password: creds.Password, Seerr: seerrTarget != nil})
	name, passwordFile := "Jellyfin", managedCredentialsFile(cfg)
	if own != nil {
		name, passwordFile = "Kino", builtinCredentialsFile(cfg)
	}
	fmt.Printf("\n%s is ready at:\n", name)
	for _, a := range addresses {
		fmt.Printf("    %s\n", a)
	}
	if creds.Password != "" {
		fmt.Printf("\nSign in with user %q. The password is in %s\n", creds.User, passwordFile)
	}
	if own != nil {
		fmt.Printf("Type one of these addresses into Swiftfin, Findroid, Infuse, Streamyfin or another Jellyfin app.\n")
		fmt.Printf("Fladder and Streamyfin take the same address for requests, as their Seerr address.\n")
	}
	if seerrTarget != nil {
		fmt.Printf("\nSeerr is at the same addresses, under /seerr/\n")
		fmt.Printf("Sign in there with the same Jellyfin user.\n")
	}
	fmt.Printf("\nTo change settings, open the Kino app.\n\n")
	if cfg.Autostart {
		go ensureAutostart(ctx, envPath, log)
	}
	if setupConsole {
		fmt.Fprintf(os.Stderr, "\nSetup finished. This window can be closed.\nThe server keeps running, and it starts again when you sign in.\n")
		releaseConsole()
	}

	idx := indexer.New(pool, cat, lib, store, log)
	idx.SetSettings(envPath)
	var seerrScanLib func(context.Context) error
	if cfg.SeerrManaged {
		if key, err := seerr.EnsureAPIKey(filepath.Join(cfg.DataDir, "seerr")); err != nil {
			log.Warn("country filter is off", "err", err)
		} else {
			base := (&seerr.Server{}).URL()
			seerrRoot := filepath.Join(cfg.DataDir, "seerr")
			places := &seerr.Places{Base: base, Key: key}
			idx.SetCountryFilter(places.Origin, envPath)
			keep := &seerr.Wanted{Base: base, Key: key, Root: seerrRoot}
			idx.SetRequested(keep.Keep)
			seerrScanLib = seerrScan(base, key, log)
		}
	}
	if own != nil {
		own.applyCountryRule(idx, envPath)
		idx.Events = own.events
		if homeIdx != nil {
			homeIdx.Events = own.events
		}
	}
	if search.Scan != nil {
		idx.OnStrm = func(ctx context.Context) { _ = search.Scan(ctx) }
	} else if seerrScanLib != nil {
		idx.OnStrm = func(ctx context.Context) { _ = seerrScanLib(ctx) }
	}
	if seerrScanLib != nil {
		idx.OnLibraryChange = func(ctx context.Context) { _ = seerrScanLib(ctx) }
	}
	hub.SetIndexer(idx)
	if cfg.JellyfinEnabled() {
		idx.SetIdentifier(jellyfin.Identifier{Client: jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)})
	} else if titles := titleLookup(cfg); titles != nil {
		idx.SetIdentifier(titles)
	} else {
		idx.KeepUnmatched()
	}
	added := startBotInbox(ctx, cfg, envPath, pool, cat, users, hub, idx, resolver, turn, log)
	loopDone := make(chan struct{})
	go func() {
		defer close(loopDone)
		syncLoop(ctx, cfg, idx, homeIdx, files, pool, cat, added, synced, log)
	}()
	go runBackups(ctx, backups, synced)
	archiveDone := make(chan struct{})
	go func() {
		defer close(archiveDone)
		if prober != nil || own != nil {
			tracks := shareTracks(public, cfg.SubtitleLanguages, describe)
			archiveLoop(ctx, cfg, envPath, cat, prober, own, pool, lib, hub, tracks, log)
		}
	}()

	var result error
	select {
	case err := <-srvErr:
		result = fmt.Errorf("cannot serve on %s: %w", cfg.GatewayListen, err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	if result == nil {
		<-loopDone
		<-archiveDone
		if serverDone != nil {
			<-serverDone
		}
	}
	return result
}

// folderUsed answers from the catalog which library folders still hold a video.
func folderUsed(ctx context.Context, cat *catalog.Catalog) func(dir, except string) (bool, error) {
	return func(dir, except string) (bool, error) { return cat.FolderUsed(ctx, dir, except) }
}

func uploadPace(cfg config.Config) tguser.Pace {
	return tguser.Pace{
		MBPerSec: cfg.UploadMBPerSec, RestMinutes: cfg.UploadRestMinutes,
		LongEveryGB: cfg.UploadLongRestEveryGB, LongRestMinutes: cfg.UploadLongRestMinutes,
		DailyGB: cfg.UploadDailyGB, Hours: cfg.UploadHours,
	}
}

// usersWarming is true while a saved Telegram sign-in has not connected and has not failed yet.
// The panel would otherwise say nobody is signed in. After a short wait it shows whatever it has.
func usersWarming(users *tguser.Manager, opened time.Time) bool {
	if users == nil || time.Since(opened) > 45*time.Second {
		return false
	}
	for _, v := range users.Views() {
		if v.Connected || v.Error != "" {
			return false
		}
	}
	return users.HasSaved()
}

// startUsers connects the Telegram accounts a person signed in to. The local files tab and the
// other tools share them, so one account never sends two files at once. It returns nil when they cannot start.
func startUsers(ctx context.Context, cfg config.Config, log *slog.Logger) *tguser.Manager {
	users, err := tguser.New(filepath.Join(cfg.DataDir, "users"), cfg.APIID, cfg.APIHash, cfg.ChannelID, uploadPace(cfg), log)
	if err != nil {
		log.Warn("user sessions are off", "err", err)
		return nil
	}
	users.Bind(ctx)
	if err := users.Connect(ctx); err != nil {
		log.Warn("user sessions did not start", "err", err)
	}
	return users
}

// startLocal lists the videos already on this computer. It never starts an upload on its own.
func startHome(cfg config.Config, envPath string, cat *catalog.Catalog, users *tguser.Manager, log *slog.Logger) *home.Service {
	svc := home.New(cfg.HomeMediaDirs)
	svc.Channel, svc.Cat, svc.EnvPath, svc.Log = cfg.HomeChannelID, cat, envPath, log
	if users != nil {
		svc.Sender = users
	}
	for _, dir := range []string{cfg.LibraryDir, cfg.DataDir} {
		if abs, err := filepath.Abs(dir); err == nil {
			svc.Exclude = append(svc.Exclude, abs)
		}
	}
	return svc
}

func startLocal(cfg config.Config, envPath string, cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, log *slog.Logger) *localmedia.Service {
	svc := localmedia.New(cfg.LocalMediaDirs)
	svc.Cat, svc.EnvPath, svc.Log = cat, envPath, log
	svc.Exclude = ownFolders(cfg)
	if users != nil {
		svc.Accounts = users
		svc.Worker = &autoupload.Worker{Cat: cat, Sessions: users, Verify: pool, Log: log}
	}
	return svc
}

func settingsPanel(envPath, dataDir string, wizard *setup.Wizard, pool *tgpool.Pool, cat *catalog.Catalog, channel, homeChannel int64, listen string, log *slog.Logger, seerr bool, ctl *accountControl, users *tguser.Manager, local *localmedia.Service, personal *home.Service, sources *tgsource.Service, news *newsfeed.Service, hub *groupHub, journal *actlog.Store, channels *chanindex.Client, requests setup.Mounter, accounts func() []panel.Account) http.Handler {
	jobs := &panelJobs{}
	opened := time.Now()
	return panel.New(panel.Options{
		Starting:  func() bool { return usersWarming(users, opened) },
		Accounts:  accounts,
		Code:      wizard.Code(),
		Session:   wizard.Session(),
		EnvPath:   envPath,
		Seerr:     seerr,
		Pace:      ctl.state,
		AccountDo: ctl.do,
		Local: func(ctx context.Context) (any, error) {
			return local.State(ctx)
		},
		LocalDo: localActions(local),
		Home: func(ctx context.Context) (any, error) {
			return personal.State(ctx)
		},
		HomeDo:       homeActions(personal),
		Sessions:     sessionsView(users),
		Sources:      sourcesView(sources, news, users),
		SourceDo:     sourcesDo(cat, sources, news, channels),
		Mirrors:      mirrorsView(cat),
		MirrorDo:     mirrorsDo(cat, pool, users, channel),
		MirrorCreate: jobs.mirrorCreate(cat, pool, users, envPath, channel),
		BotCreate:    jobs.botCreate(users, envPath, channel),

		SubtitleChannel:   subtitleChannelView(cat, users),
		SubtitleChannelDo: jobs.subtitleChannelDo(cat, pool, users, envPath, channel),
		ShareDo:           newLibraryShare(users, ctl, jobs, cat, news, channel, homeChannel, envPath).do,
		BotMode:           setBotMode(pool, users, cat),
		MakeBotAdmin:      botPromoter(users),
		OnBotAdded: func(usernames []string) {
			if users == nil {
				return
			}
			go func() {
				bctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
				defer cancel()
				for _, name := range usernames {
					botInlineMode.enable(bctx, users, cat, strings.TrimPrefix(name, "@"), log)
				}
			}()
		},
		Job:      jobs.view,
		StartJob: jobs.startKind,
		Forum:    forumView(cat, hub),
		ForumDo:  forumDo(envPath, cat, hub, pool),
		Verify:   connectBots(dataDir, log),
		Restart:  func() error { return scheduleRestart(restartStop) },
		ApplyUpdate: func(ctx context.Context) error {
			if err := version.Install(ctx); err != nil {
				return err
			}
			return scheduleRestart(restartStop)
		},
		AutoFilter: autoFilter(envPath),
		Requests:   requests,
		Totals: func() map[string]panel.Total {
			out := map[string]panel.Total{}
			for _, c := range pool.Stats() {
				out[fmt.Sprintf("bot:%d", c.ID)] = panel.Total{Work: c.Reads + c.Writes + c.Failures, Bytes: c.ReadBytes}
			}
			for k, n := range journal.Totals() {
				if strings.HasPrefix(k, "account:") {
					out[k] = panel.Total{Work: n}
				}
			}
			return out
		},
		Paused:    hold.Stopped,
		SetPaused: hold.Set,
		Logs: func(kind string, id int64, page, limit int) (any, int, error) {
			if journal == nil {
				return []actlog.Entry{}, 0, nil
			}
			items, total, err := journal.List(kind, id, page, limit)
			return items, total, err
		},
		Bots: func() []panel.LiveBot { return liveBots(pool, users, cat) },
		URLs: func() []string { return reachableAddresses(listen) },
		SameChannel: func(id int64) error {
			return checkChannelUnchanged(context.Background(), cat, id)
		},
	})
}

// liveBots tells how each bot is and what it did since the start.
func liveBots(pool *tgpool.Pool, users *tguser.Manager, cat *catalog.Catalog) []panel.LiveBot {
	out := make([]panel.LiveBot, 0)
	counts := map[int64]*panel.Counters{}
	for _, c := range pool.Stats() {
		counts[c.ID] = &panel.Counters{
			Reads: c.Reads, ReadBytes: c.ReadBytes, Writes: c.Writes, Failures: c.Failures,
			Floods: c.Floods, Running: c.Running, LastUnix: c.LastUnix, WaitUntilUnix: c.WaitUntilUnix,
		}
	}
	for _, st := range pool.Statuses() {
		msg := ""
		if st.Err != nil {
			msg = st.Err.Error()
		}
		var accounts botAccounts
		if users != nil {
			accounts = users
		}
		talk, inline := botModeStatuses(context.Background(), accounts, cat, st)
		out = append(out, panel.LiveBot{
			BotTalk: talk, Inline: inline,
			ID: st.ID, Name: st.Username, OK: st.Ready && st.IsAdmin, Admin: st.IsAdmin, Error: msg,
			ChannelTitle: st.ChannelTitle, Counters: counts[st.ID],
		})
	}
	return out
}

func mirrorsView(cat *catalog.Catalog) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		list, err := cat.Mirrors(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(list))
		for _, m := range list {
			n, err := cat.MirrorSent(ctx, m.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"id": m.ID, "channel_id": m.ChannelID, "title": m.Title,
				"bot_id": m.BotID, "kinds": m.Kinds, "error": m.Error, "sent": n,
				"username": m.Username,
			})
		}
		return out, nil
	}
}

func mirrorsDo(cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, main int64) func(*http.Request, string, map[string]any) (any, error) {
	return func(r *http.Request, action string, body map[string]any) (any, error) {
		switch action {
		case "remove":
			id := int64(number(body["id"]))
			if id <= 0 {
				return nil, errors.New("that mirror is not listed")
			}
			if err := cat.DeleteMirror(r.Context(), id); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		case "add", "save":
			kinds, err := kindList(body["kinds"])
			if err != nil {
				return nil, err
			}
			if action == "add" {
				ctx := tguser.Prioritise(r.Context())
				channelID, username, err := mirror.ParseTarget(fmt.Sprint(body["channel"]))
				if err != nil {
					return nil, err
				}
				if channelID != 0 && channelID == main {
					return nil, errors.New("that is the main channel")
				}
				acceptBot, err := pool.ReadyBot()
				if err != nil {
					return nil, err
				}
				id, title, err := pool.AcceptMirror(ctx, acceptBot, channelID, username)
				if err != nil {
					return nil, err
				}
				pool.ForgetMirrorDenials(id)
				if _, err := cat.AddMirror(r.Context(), id, 0, title, kinds); err != nil {
					return nil, err
				}
				// Muted once, when the channel is first listed. A mirror only receives copies, so the
				// account has no reason to hear about each one. A failure here never blocks the mirror.
				if err := muteMirror(ctx, users, id); err != nil {
					slog.Warn("could not mute the mirror channel", "channel", id, "err", err)
				}
				return map[string]any{"ok": true}, nil
			}
			id := int64(number(body["id"]))
			if id <= 0 {
				return nil, errors.New("that mirror is not listed")
			}
			list, err := cat.Mirrors(r.Context())
			if err != nil {
				return nil, err
			}
			var current catalog.Mirror
			found := false
			for _, m := range list {
				if m.ID == id {
					current = m
					found = true
				}
			}
			if !found {
				return nil, errors.New("that mirror is not listed")
			}
			acceptBot, err := pool.ReadyBot()
			if err != nil {
				return nil, err
			}
			got, title, err := pool.AcceptMirror(tguser.Prioritise(r.Context()), acceptBot, current.ChannelID, "")
			if err != nil {
				return nil, err
			}
			if got != current.ChannelID {
				return nil, errors.New("the bots cannot see this mirror")
			}
			if _, err := cat.UpdateMirror(r.Context(), id, 0, title, kinds); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		case "visibility":
			return mirrorVisibility(r, cat, users, body)
		case "admin":
			return mirrorAdmin(r, pool, users, body)
		case "check":
			return checkBots(r, cat, pool, users, main, body)
		default:
			return nil, errors.New("unknown action")
		}
	}
}

func kindList(v any) ([]string, error) {
	raw, _ := v.([]any)
	in := make([]string, 0, len(raw))
	for _, item := range raw {
		s, _ := item.(string)
		if s != "" {
			in = append(in, s)
		}
	}
	return catalog.NormalizeKinds(in)
}

// localActions runs what the Local files tab asks for. Every upload and every delete starts from a
// button press that names the files.
func localActions(svc *localmedia.Service) func(*http.Request, string, map[string]any) (any, error) {
	return func(r *http.Request, action string, body map[string]any) (any, error) {
		switch action {
		case "scan":
			svc.Scan(r.Context())
			return nil, nil
		case "folder":
			if dir, _ := body["add"].(string); dir != "" {
				return nil, svc.AddFolder(dir)
			}
			if dir, _ := body["remove"].(string); dir != "" {
				return nil, svc.RemoveFolder(dir)
			}
			return nil, errors.New("nothing to change")
		case "upload":
			return svc.Queue(r.Context(), idList(body["ids"]))
		case "cancel":
			return svc.Unqueue(r.Context(), idList(body["ids"]))
		case "delete":
			return svc.Remove(r.Context(), idList(body["ids"]))
		case "delete_synced":
			return svc.RemoveSynced(r.Context())
		default:
			return nil, errors.New("unknown action")
		}
	}
}

func idList(v any) []int64 {
	list, _ := v.([]any)
	out := make([]int64, 0, len(list))
	for _, item := range list {
		if n := int64(number(item)); n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func number(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	default:
		return 0
	}
}

func managedCredentialsFile(cfg config.Config) string {
	return filepath.Join(cfg.DataDir, "jellyfin", "credentials.json")
}

// startManaged installs Jellyfin if needed. Its setup runs later, once the server answers.
func startManaged(ctx context.Context, cfg config.Config, wizard *setup.Wizard, log *slog.Logger) (*managed.Server, managed.Credentials, error) {
	release, err := managed.ReleaseFor(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, managed.Credentials{}, err
	}
	base, err := filepath.Abs(filepath.Join(cfg.DataDir, "jellyfin"))
	if err != nil {
		return nil, managed.Credentials{}, err
	}
	client := &http.Client{Timeout: 30 * time.Minute}
	wizard.SetStatus(setup.Status{Stage: "Preparing Jellyfin", Percent: 5})
	paths, err := managed.Install(ctx, filepath.Join(base, "bin"), release, client, newInstallReporter(wizard, 5, 30, 40).Progress)
	if err != nil {
		return nil, managed.Credentials{}, err
	}
	return &managed.Server{Paths: paths, DataDir: filepath.Join(base, "server"), Port: managedPort, Log: log}, managed.Credentials{}, nil
}

func finishManaged(ctx context.Context, cfg config.Config, server *managed.Server) (managed.Credentials, error) {
	library, err := filepath.Abs(cfg.LibraryDir)
	if err != nil {
		return managed.Credentials{}, err
	}
	b := &managed.Bootstrap{
		URL:       server.URL(),
		StateFile: managedCredentialsFile(cfg),
		MoviesDir: filepath.Join(library, "Movies"),
		ShowsDir:  filepath.Join(library, "Shows"),
		HomeDir:   filepath.Join(library, "Home"),
		Language:  cfg.SubtitleLanguage,
	}
	return b.Run(ctx)
}

// seerrJellyfin is the address Seerr uses to call Jellyfin. Seerr runs on this machine, so a
// loopback address in the settings works as it is.
func seerrJellyfin(cfg config.Config) (string, int, error) {
	if cfg.JellyfinURL == "" {
		return seerr.JellyfinHost, managedPort, nil
	}
	u, err := url.Parse(cfg.JellyfinURL)
	if err != nil {
		return "", 0, fmt.Errorf("JELLYFIN_URL: %w", err)
	}
	port := 8096
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", 0, fmt.Errorf("JELLYFIN_URL: %w", err)
		}
		port = n
	}
	host := u.Hostname()
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		host = seerr.JellyfinHost
	}
	return host, port, nil
}

// publicBase is an address a browser on another device can open. Seerr stores one, for the
// Play on Jellyfin link.
func publicBase(cfg config.Config) string {
	if cfg.GatewayPublicURL != "" {
		return cfg.GatewayPublicURL
	}
	for _, a := range reachableAddresses(cfg.GatewayListen) {
		if !strings.Contains(a, "://localhost") && !strings.Contains(a, "://127.") {
			return a
		}
	}
	return cfg.LoopbackURL()
}

// reachableAddresses lists how others on the network can reach this machine.
func reachableAddresses(listen string) []string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return nil
	}
	if host != "" && host != "0.0.0.0" && host != "::" {
		return []string{"http://" + net.JoinHostPort(host, port)}
	}
	out := []string{"http://localhost:" + port}
	interfaces, err := net.Interfaces()
	if err != nil {
		return out
	}
	for _, in := range interfaces {
		if in.Flags&net.FlagUp == 0 || virtualAdapter(in.Name) {
			continue
		}
		addrs, err := in.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && usableAddress(n.IP) {
				out = append(out, "http://"+net.JoinHostPort(n.IP.String(), port))
			}
		}
	}
	return out
}

// virtualAdapter leaves out networks that exist only inside this machine, such as those of Docker
// and WSL, because no phone or TV can reach them.
func virtualAdapter(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"vethernet", "docker", "br-", "veth", "virbr", "wsl", "vmware", "virtualbox"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// usableAddress accepts home network addresses and the 100.64.0.0/10 range used by mesh VPNs such
// as Tailscale, which also work away from home.
func usableAddress(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4.IsPrivate() || (v4[0] == 100 && v4[1]&0xC0 == 64)
}

func setupSubtitles(ctx context.Context, cfg config.Config, cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, prober *jellyfin.Prober, log *slog.Logger) error {
	if cfg.SubtitleLanguage == "" {
		log.Info("SUBTITLE_LANGUAGE is not set, so subtitles are not handled")
		return nil
	}
	tools, err := subtitles.FindTools(cfg.FFprobePath)
	if err != nil {
		log.Warn("subtitle checks are off", "err", err)
		return nil
	}
	jf := jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)
	// shortcut: one language, because Jellyfin keeps what is uploaded and a second check would add it twice.
	// Ask Jellyfin what an item has before giving it the whole list.
	saved := &savedTitles{root: savedRoot(cfg.DataDir), log: log, favorites: func(ctx context.Context) (movies, series map[int]bool, err error) {
		titles, err := jf.Favorites(ctx)
		return titles.Movies, titles.Series, err
	}}
	resolvers, err := newResolvers(ctx, cfg, cfg.SubtitleLanguages[:1], cat, pool, users, tools, saved, log)
	if err != nil {
		return err
	}
	prober.Subtitles = resolvers[0]
	prober.SubtitleLanguage = lang.ISO3(cfg.SubtitleLanguage)
	return nil
}

// newResolvers finds subtitles, with one resolver for each language. tools may be empty when there is
// no ffprobe.
func newResolvers(ctx context.Context, cfg config.Config, codes []string, cat *catalog.Catalog, pool *tgpool.Pool, users *tguser.Manager, tools subtitles.Tools, saved *savedTitles, log *slog.Logger) ([]*subtitles.Resolver, error) {
	changed, err := cat.SwitchSubtitleLanguages(ctx, codes...)
	if err != nil {
		return nil, fmt.Errorf("subtitle languages: %w", err)
	}
	if changed {
		log.Info("subtitle languages changed, checking every file again", "languages", codes)
	}
	var subdl *subtitles.SubDL
	if len(cfg.SubDLKeys) > 0 {
		subdl = subtitles.NewSubDL(cfg.SubDLKeys)
	}
	// One client for every language, because they share the downloads of a day.
	openSubtitles := subtitles.NewOpenSubtitles(cfg.OpenSubtitlesKey)
	shared := sharedIndex(cfg, pool, users, log)
	var out []*subtitles.Resolver
	for _, code := range codes {
		resolver := &subtitles.Resolver{Tools: tools, Language: code, Local: &subarchive.ChannelSubs{
			Catalog: cat, Channel: pool, Language: code,
		}}
		out = append(out, resolver)
		if !cfg.SubtitlesOnline {
			continue
		}
		if provider, ok := subtitles.NewSubPlus(code); ok {
			resolver.Provider = provider
		} else {
			log.Warn("sub-plus.ir does not offer this language, so that source is off", "language", code)
		}
		resolver.SubDL, resolver.Remote, resolver.Saved = subdl, tgsearch.Remote(users), saved.allows
		resolver.OpenSubtitles, resolver.Shared = openSubtitles, shared
		if code == translated(codes) {
			if english, ok := subtitles.NewSubPlus("en"); ok {
				resolver.English = english
			}
			resolver.Gemini = subtitles.NewGemini(cfg.GeminiAPIKey)
		}
	}
	return out, nil
}

// translated is the one language English subtitles are translated into, because each translation costs
// a part of the daily quota. It is the most preferred language that is not English, or empty.
func translated(codes []string) string {
	for _, code := range codes {
		if code != "en" {
			return code
		}
	}
	return ""
}

// openGroup prepares the shared library on the main channel. Nil means it is off, and the channel
// is read as it always was.
func openGroup(ctx context.Context, cfg config.Config, envPath string, pool *tgpool.Pool, cat *catalog.Catalog, users *tguser.Manager, sources *tgsource.Service, news *newsfeed.Service, lib *library.Library, log *slog.Logger) (*intake.Service, error) {
	if !cfg.SignedLibrary {
		return nil, nil
	}
	key, err := sign.LoadOrCreate(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("library key: %w", err)
	}
	if err := pool.PublishAbout(ctx, sign.AboutLine(key.Public())); err != nil {
		return nil, fmt.Errorf("publish library key: %w", err)
	}
	var bots []int64
	for _, token := range cfg.BotTokens {
		id, err := config.BotID(token)
		if err != nil {
			return nil, err
		}
		bots = append(bots, id)
	}
	trust := &sign.Trust{State: cat, Own: key.Public()}
	svc := &intake.Service{
		Cat: cat, TG: pool, Key: key, Trust: trust, Bots: bots,
		DeleteOriginals: cfg.InboxDeleteOriginals, Lang: cfg.SubtitleLanguage, Log: log,
		// A post starts as "subtitles" only when this installation will prepare them.
		Subtitles: archivesSubtitles(cfg),
		Sizes:     func() indexqual.Set { return indexqual.Load(envPath) },
		Blocks:    pool,
	}
	svc.Fingerprint = func(ctx context.Context, f media.File) (fileid.Sample, error) {
		return fingerprint(ctx, pool, f)
	}
	tools, toolsErr := subtitles.FindTools(cfg.FFprobePath)
	inspect := func(ctx context.Context, messageID int) (subtitles.Inspection, error) {
		if toolsErr != nil {
			return subtitles.Inspection{}, toolsErr
		}
		return tools.Inspect(ctx, lib.StreamURL(messageID))
	}
	probe := func(ctx context.Context, messageID int) ([]sign.Track, int, error) {
		info, err := inspect(ctx, messageID)
		if err != nil {
			return nil, 0, err
		}
		return softTracks(info), info.Seconds, nil
	}
	if toolsErr == nil {
		svc.Inspect = func(ctx context.Context, messageID int) (intake.Probe, error) {
			info, err := inspect(ctx, messageID)
			if err != nil {
				return intake.Probe{}, err
			}
			return intake.Probe{Tracks: softTracks(info), Seconds: info.Seconds, Audio: audioStreams(info)}, nil
		}
	}
	if cfg.SeerrManaged {
		// Seerr keeps TMDB's data. With it, a track in another language than the film's own is a dub.
		key, err := seerr.EnsureAPIKey(filepath.Join(cfg.DataDir, "seerr"))
		if err != nil {
			log.Warn("cannot tell dubbed audio from original", "err", err)
		} else {
			langs := &seerr.Languages{Base: (&seerr.Server{}).URL(), Key: key}
			svc.OriginalLanguage = langs.Original
		}
	}
	svc.Check = &sign.Checker{
		Key: key, Trust: trust, Log: log,
		Verify: func(ctx context.Context, f media.File, m sign.Meta) error {
			return verifyPost(ctx, pool, f, m, func(ctx context.Context) ([]sign.Track, int, error) {
				return probe(ctx, f.MessageID)
			}, toolsErr == nil)
		},
	}
	if cfg.JellyfinEnabled() {
		ident := jellyfin.Identifier{Client: jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)}
		svc.Identify = func(ctx context.Context, title string, year int, episode bool) (int, string, bool, error) {
			if episode {
				return ident.SeriesMeta(ctx, title)
			}
			return ident.MovieMeta(ctx, title, year)
		}
	} else if titles := titleLookup(cfg); titles != nil {
		svc.Identify = titles.Meta
		svc.Film = func(ctx context.Context, id int) (tmdb.Title, error) { return titles.Title(ctx, id, false) }
	}
	if users != nil {
		if sources != nil {
			sources.InReady = users.InReady
		}
		if news != nil {
			news.InReady = users.InReady
		}
	}
	log.Info("shared library is on", "key", key.KeyID())
	return svc, nil
}

// softTracks lists the subtitle tracks of an inspected file, with the stream number of each.
func softTracks(info subtitles.Inspection) []sign.Track {
	var soft []sign.Track
	for _, track := range info.Tracks {
		if track.Kind != "subtitle" {
			continue
		}
		lang := track.Language
		if lang == "" {
			lang = "und"
		}
		soft = append(soft, sign.Track{Lang: lang, Codec: subtitleCodec(track.Codec), Index: track.Index, HasIndex: true})
	}
	return soft
}

// audioStreams lists the audio streams of a file, with the language and title each one carries.
func audioStreams(info subtitles.Inspection) []naming.AudioIn {
	var out []naming.AudioIn
	for _, track := range info.Tracks {
		if track.Kind == "audio" {
			out = append(out, naming.AudioIn{Lang: track.Language, Title: track.Title, Index: track.Index})
		}
	}
	return out
}

// fingerprint reads the first and the last blocks of a file through the bots.
func fingerprint(ctx context.Context, pool *tgpool.Pool, f media.File) (fileid.Sample, error) {
	return fileid.Read(ctx, f.Size, func(ctx context.Context, block int64) ([]byte, error) {
		return pool.FetchBlock(ctx, f.MessageID, f.DocID, block, f.Size)
	})
}

// verifyPost is the quick check of a post made by a key this installation does not know well: it
// reads two or three blocks and the head of the file, and compares them with what the caption
// says. It returns an error wrapping sign.ErrMismatch when the file is not what it claims. Any
// other error means the check could not be made.
func verifyPost(ctx context.Context, pool *tgpool.Pool, f media.File, m sign.Meta, inspect func(context.Context) ([]sign.Track, int, error), canInspect bool) error {
	if m.Hash != "" || m.OSDb != "" {
		sample, err := fingerprint(ctx, pool, f)
		if err != nil {
			return err
		}
		if m.Hash != "" && sample.Hash() != m.Hash {
			return fmt.Errorf("%w: the content hash differs", sign.ErrMismatch)
		}
		if m.OSDb != "" && sample.OSDb() != m.OSDb {
			return fmt.Errorf("%w: the OpenSubtitles hash differs", sign.ErrMismatch)
		}
	}
	if !canInspect || (m.Duration == 0 && len(m.Soft) == 0) {
		return nil
	}
	tracks, seconds, err := inspect(ctx)
	if err != nil {
		return err
	}
	if m.Duration > 0 && seconds > 0 && absInt(seconds-m.Duration) > 2 {
		return fmt.Errorf("%w: the file runs %d s, the caption says %d s", sign.ErrMismatch, seconds, m.Duration)
	}
	// A list that was cut to fit is only a prefix, so it is compared as far as it goes.
	if !m.Cut && len(m.Soft) > 0 && len(m.Soft) != len(tracks) {
		return fmt.Errorf("%w: the file has %d subtitle tracks, the caption says %d", sign.ErrMismatch, len(tracks), len(m.Soft))
	}
	for i, want := range m.Soft {
		if i >= len(tracks) {
			break
		}
		got := tracks[i]
		if want.Lang != got.Lang || want.Codec != got.Codec || (want.HasIndex && want.Index != got.Index) {
			return fmt.Errorf("%w: subtitle track %d differs", sign.ErrMismatch, i)
		}
	}
	return nil
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func subtitleCodec(name string) string {
	switch strings.ToLower(name) {
	case "subrip", "srt", "text", "mov_text":
		return "srt"
	case "ass", "ssa":
		return "ass"
	case "webvtt", "vtt":
		return "vtt"
	case "hdmv_pgs_subtitle":
		return "pgs"
	case "dvd_subtitle":
		return "vob"
	default:
		if name == "" {
			return "sub"
		}
		return strings.ToLower(name)
	}
}

func forumView(cat *catalog.Catalog, hub *groupHub) func(context.Context) (any, error) {
	return func(ctx context.Context) (any, error) {
		group, groupErr := hub.Get(), hub.Err()
		enabled := hub != nil && hub.enabled
		groupOn, _ := cat.StateValue(ctx, "library.signed")
		del, _ := cat.StateValue(ctx, "inbox.delete_originals")
		view := map[string]any{
			"group":            groupOn == "true" || (groupOn == "" && enabled),
			"delete_originals": del == "true" || del == "1",
			"share_subtitles":  switchOn(ctx, cat, shareStateKey, hub != nil && hub.share),
		}
		if groupErr != "" {
			view["error"] = groupErr
		}
		if group == nil {
			return view, nil
		}
		view["fingerprint"] = group.Key.KeyID()
		rows, err := group.Trust.List(ctx)
		if err != nil {
			return nil, err
		}
		view["trusted"] = rows
		if del == "" {
			view["delete_originals"] = group.DeleteOriginals
		}
		return view, nil
	}
}

func forumDo(envPath string, cat *catalog.Catalog, hub *groupHub, pool *tgpool.Pool) func(*http.Request, string, map[string]any) (any, error) {
	return func(r *http.Request, action string, body map[string]any) (any, error) {
		ctx := r.Context()
		group := hub.Get()
		switch action {
		case "group":
			on := truthy(body["on"])
			if err := setup.UpdateEnv(envPath, map[string]string{"SIGNED_LIBRARY": strconv.FormatBool(on)}); err != nil {
				return nil, err
			}
			if err := cat.SetStateValue(ctx, "library.signed", strconv.FormatBool(on)); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "restart": true}, nil
		case "originals", "subtitles":
			env, key := "INBOX_DELETE_ORIGINALS", "inbox.delete_originals"
			if action == "subtitles" {
				env, key = "SHARE_SUBTITLES", shareStateKey
			}
			value := strconv.FormatBool(truthy(body["on"]))
			if err := setup.UpdateEnv(envPath, map[string]string{env: value}); err != nil {
				return nil, err
			}
			if err := cat.SetStateValue(ctx, key, value); err != nil {
				return nil, err
			}
			return map[string]any{"ok": true}, nil
		case "recheck":
			msg, err := hub.Retry(ctx)
			if err != nil {
				return nil, err
			}
			return map[string]any{"ok": true, "message": msg}, nil
		case "trust_lookup", "trust_add", "trust_remove":
			if group == nil {
				return nil, errors.New("turn on the shared library and restart before editing the trust list")
			}
			if action == "trust_remove" {
				fp, _ := body["fingerprint"].(string)
				if err := group.Trust.Remove(ctx, fp); err != nil {
					return nil, err
				}
				return map[string]any{"ok": true}, nil
			}
			name, _ := body["username"].(string)
			pub, err := pool.PublicKey(ctx, name)
			if err != nil {
				return nil, err
			}
			if action == "trust_add" {
				if err := group.Trust.Add(ctx, pub); err != nil {
					return nil, err
				}
			}
			return map[string]any{"ok": true, "fingerprint": sign.KeyID(pub)}, nil
		default:
			return nil, errors.New("unknown action")
		}
	}
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.EqualFold(t, "true") || t == "1"
	default:
		return false
	}
}

// archivesSubtitles reports that archiveLoop will work here. Without Jellyfin the tracks of a video
// are only known when ffprobe is there.
func archivesSubtitles(cfg config.Config) bool {
	if cfg.ExtractBytesPerSecond == 0 {
		return false
	}
	if !cfg.Standalone() {
		return cfg.JellyfinEnabled()
	}
	_, err := subtitles.FindTools(cfg.FFprobePath)
	return err == nil
}

// archiveLoop keeps the embedded subtitles of every video in the channel, one video at a time. The
// tracks come from prober, or from own without an external Jellyfin.
func archiveLoop(ctx context.Context, cfg config.Config, envPath string, cat *catalog.Catalog, prober *jellyfin.Prober, own *builtin, pool *tgpool.Pool, lib *library.Library, hub *groupHub,
	tracks func(context.Context, media.File, jellyfin.Located, string, []subarchive.Entry), log *slog.Logger,
) {
	if cfg.ExtractBytesPerSecond == 0 {
		log.Info("subtitle extraction is off")
		return
	}
	tools, err := subtitles.FindTools(cfg.FFprobePath)
	if err != nil {
		log.Warn("subtitle extraction is off", "err", err)
		return
	}
	w := &subarchive.Worker{
		Catalog: cat, Channel: pool, Extractor: tools,
		Open: func(ctx context.Context, f media.File) io.ReaderAt {
			return pool.Open(ctx, f.MessageID, f.DocID, f.Size)
		},
		StreamURL: lib.StreamURL, Log: log, Settings: envPath, Share: tracks,
	}
	if own != nil {
		w.Probes, w.Rules = own.subs, own.rules
	} else if err := archiveForJellyfin(ctx, cfg, prober, w); err != nil {
		log.Warn("subtitle extraction is off", "err", err)
		return
	}
	if cfg.SignedLibrary {
		w.Forum = lazyForum{hub}
	}
	if hold.Wait(ctx) != nil {
		return
	}
	drain := func(step func(context.Context) (bool, error)) func(context.Context) {
		return func(work context.Context) {
			for {
				did, err := step(work)
				if err != nil && work.Err() == nil {
					log.Warn("subtitle archive step failed", "err", err)
				}
				if !did || err != nil || work.Err() != nil {
					return
				}
			}
		}
	}
	verify := func(work context.Context) {
		if err := w.Verify(work); err != nil && work.Err() == nil {
			log.Warn("subtitle cache check failed", "err", err)
		}
	}
	// Each job has its own loop. The hourly check walks every finished file, and one read of a whole
	// video lasts most of an hour. Neither may keep a new film waiting.
	var jobs sync.WaitGroup
	jobs.Go(func() { repeatWork(ctx, archiveIdle, drain(w.RunOnce)) })
	jobs.Go(func() { repeatWork(ctx, archiveIdle, drain(w.RunWhole)) })
	jobs.Go(func() { repeatWork(ctx, reconcileEvery, verify) })
	jobs.Wait()
}

// archiveForJellyfin makes the worker ask an external Jellyfin for the tracks and fill its cache.
func archiveForJellyfin(ctx context.Context, cfg config.Config, prober *jellyfin.Prober, w *subarchive.Worker) error {
	client := jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey)
	dataDir := cfg.JellyfinDataDir
	if dataDir == "" {
		var err error
		if dataDir, err = client.ProgramDataPath(ctx); err != nil {
			return fmt.Errorf("cannot ask Jellyfin for its data folder: %w", err)
		}
	}
	root := filepath.Join(dataDir, "data", "subtitles")
	if _, err := os.Stat(filepath.Dir(root)); err != nil {
		return fmt.Errorf("set JELLYFIN_DATA_DIR to Jellyfin's data folder, %s is not it", dataDir)
	}
	w.Client, w.Prober, w.SubtitlesRoot, w.Resolver = client, prober, root, prober.Replacements()
	return nil
}

// sweepEvery is how often unused video blocks are looked for.
const sweepEvery = time.Hour

// sweepCache runs also while automatic work is paused, because it only frees this disk.
func sweepCache(ctx context.Context, store *blockstore.Store, log *slog.Logger) {
	tick := time.NewTicker(sweepEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if freed := store.Sweep(); freed > 0 {
			log.Info("unused video cache deleted", "bytes", freed)
		}
	}
}

// repeatWork runs a job at once and then at every interval, until ctx ends. It does nothing while
// automatic work is paused, and starts again as soon as that is over.
func repeatWork(ctx context.Context, every time.Duration, job func(context.Context)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if !hold.Stopped() {
			work, stop := hold.Begin(ctx)
			job(work)
			stop()
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-hold.Changed():
		}
	}
}

func syncHome(ctx context.Context, idx *indexer.Indexer, log *slog.Logger) {
	if idx == nil {
		return
	}
	if err := idx.Rewrite(ctx); err != nil && ctx.Err() == nil {
		log.Warn("home library refresh failed", "err", err)
	}
	added, err := idx.Sync(ctx, indexer.IncrementalWindow)
	if err != nil && ctx.Err() == nil {
		log.Warn("home sync failed", "err", err)
	}
	if added > 0 {
		log.Info("home sync finished", "added", added)
	}
	if _, err := idx.Reconcile(ctx); err != nil && ctx.Err() == nil {
		log.Warn("home reconcile failed", "err", err)
	}
}

// afterSync runs a service at once, or, when wait is set, after the channel was synced.
func afterSync(ctx context.Context, wait bool, synced <-chan struct{}, run func(context.Context)) {
	if wait {
		select {
		case <-ctx.Done():
			return
		case <-synced:
		}
	}
	run(ctx)
}

func syncLoop(parent context.Context, cfg config.Config, idx, homeIdx *indexer.Indexer, files preparer, pool *tgpool.Pool, cat *catalog.Catalog, sent <-chan struct{}, synced chan<- struct{}, log *slog.Logger) {
	ctx := parent
	probe := func(refresh bool) {
		if files == nil {
			return
		}
		if err := files.Run(ctx, refresh); err != nil && ctx.Err() == nil {
			log.Warn("probing stopped early", "err", err)
		}
	}
	reconcile := func() {
		removed, err := idx.Reconcile(ctx)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("reconcile failed", "err", err)
			}
			return
		}
		if removed > 0 {
			log.Info("reconcile finished", "removed", removed)
		}
	}

	// identify looks up movies posted without a year. probe then scans the new .nfo files, and
	// refresh makes the media server drop what it had kept for them.
	identify := func() []media.File {
		changed, err := idx.Identify(ctx)
		if err != nil && ctx.Err() == nil {
			log.Warn("cannot identify titles", "err", err)
		}
		return changed
	}
	refresh := func(changed []media.File) {
		if files == nil || len(changed) == 0 {
			return
		}
		if err := files.RefreshMetadata(ctx, changed); err != nil && ctx.Err() == nil {
			log.Warn("cannot refresh metadata", "err", err)
		}
	}

	if hold.Wait(parent) != nil {
		return
	}
	work, stop := hold.Begin(parent)
	ctx = work
	if err := idx.Rewrite(ctx); err != nil && ctx.Err() == nil {
		log.Error("cannot refresh .strm files", "err", err)
	}
	added, err := idx.Sync(ctx, indexer.FullWindow)
	if err != nil && ctx.Err() == nil {
		log.Warn("initial sync failed", "err", err)
	}
	log.Info("initial sync finished", "added", added)
	// The first backup waits for the whole channel, so a failed full sync is tried again.
	complete := err == nil
	if complete {
		close(synced)
	}
	reconcile()
	changed := identify()
	if homeIdx != nil {
		if added, err := homeIdx.Sync(ctx, indexer.FullWindow); err != nil && ctx.Err() == nil {
			log.Warn("initial home sync failed", "err", err)
		} else if added > 0 {
			log.Info("initial home sync finished", "added", added)
		}
	}
	warmUp(ctx, cat, pool, log)
	probe(true)
	refresh(changed)
	stop()
	ctx = parent
	if parent.Err() != nil {
		return
	}

	syncTick := time.NewTicker(cfg.SyncInterval)
	defer syncTick.Stop()
	reconcileTick := time.NewTicker(reconcileEvery)
	defer reconcileTick.Stop()
	for {
		select {
		case <-parent.Done():
			return
		case <-hold.Changed():
		case <-sent:
			if hold.Stopped() {
				continue
			}
			ctx, stop = hold.Begin(parent)
			probe(true)
			stop()
			ctx = parent
		case <-syncTick.C:
			if hold.Stopped() {
				continue
			}
			ctx, stop = hold.Begin(parent)
			window := indexer.IncrementalWindow
			if !complete {
				window = indexer.FullWindow
			}
			added, err = idx.Sync(ctx, window)
			if err != nil && parent.Err() == nil && ctx.Err() == nil {
				log.Warn("sync failed", "err", err)
			}
			if err == nil && !complete {
				complete = true
				close(synced)
			}
			if err := idx.RefreshStatus(ctx); err != nil && parent.Err() == nil && ctx.Err() == nil {
				log.Warn("cannot refresh post status", "err", err)
			}
			if added > 0 {
				probe(true)
			}
			syncHome(ctx, homeIdx, log)
			stop()
			ctx = parent
		case <-reconcileTick.C:
			if hold.Stopped() {
				continue
			}
			ctx, stop = hold.Begin(parent)
			if err := idx.Rewrite(ctx); err != nil && ctx.Err() == nil {
				log.Error("cannot refresh .strm files", "err", err)
			}
			reconcile()
			changed := identify()
			probe(true)
			refresh(changed)
			syncHome(ctx, homeIdx, log)
			stop()
			ctx = parent
		}
	}
}

func homeActions(svc *home.Service) func(*http.Request, string, map[string]any) (any, error) {
	return func(_ *http.Request, action string, body map[string]any) (any, error) {
		switch action {
		case "folder":
			if body["remove"] != nil {
				return nil, svc.RemoveFolder(fmt.Sprint(body["path"]))
			}
			return nil, svc.AddFolder(fmt.Sprint(body["path"]))
		case "sync":
			n, err := svc.Sync(context.Background())
			if err != nil {
				return nil, err
			}
			return map[string]any{"queued": n}, nil
		default:
			return nil, errors.New("unknown action")
		}
	}
}

// warmUp opens every bot's connection to the data center of the first file.
func warmUp(ctx context.Context, cat *catalog.Catalog, pool *tgpool.Pool, log *slog.Logger) {
	all, err := cat.All(ctx)
	if err != nil || len(all) == 0 {
		return
	}
	began := time.Now()
	wctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	pool.Warm(wctx, all[0].MessageID, all[0].DocID)
	log.Info("bots warmed up", "took", time.Since(began).Round(time.Millisecond))
}

func waitForBots(ctx context.Context, pool *tgpool.Pool, log *slog.Logger) error {
	wctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	pool.WaitSettled(wctx)
	var failures []error
	for _, st := range pool.Statuses() {
		if !st.Ready {
			failures = append(failures, fmt.Errorf("bot %d: %v", st.ID, st.Err))
		}
	}
	if pool.ReadyCount() == 0 {
		return fmt.Errorf("no bot could connect:\n%w", errors.Join(failures...))
	}
	for _, f := range failures {
		log.Warn("bot is not ready", "err", f)
	}
	log.Info("bots ready", "ready", pool.ReadyCount(), "failed", len(failures))
	return nil
}

// checkChannelUnchanged stops a changed channel id from serving another channel's
// message ids through existing .strm files.
func checkChannelUnchanged(ctx context.Context, cat *catalog.Catalog, channel int64) error {
	all, err := cat.All(ctx)
	if err != nil {
		return err
	}
	if len(all) > 0 && all[0].ChannelID != channel {
		return fmt.Errorf("the catalog belongs to channel %d, not %d: use a new DATA_DIR and LIBRARY_DIR for a different channel",
			all[0].ChannelID, channel)
	}
	return nil
}

// publishAddress tells the user's own Jellyfin to announce this service's address when clients search
// the network. Without it an app such as Android TV finds Jellyfin's own port first, bypasses this
// service, and loses its fixes. The managed server never answers such searches, so it needs nothing.
func publishAddress(ctx context.Context, cfg config.Config, log *slog.Logger) {
	u, err := url.Parse(cfg.GatewayPublicURL)
	if err != nil || u.Host == "" {
		return
	}
	if ip := net.ParseIP(u.Hostname()); (ip != nil && ip.IsLoopback()) || strings.EqualFold(u.Hostname(), "localhost") {
		return
	}
	changed, err := jellyfin.New(cfg.JellyfinURL, cfg.JellyfinAPIKey).PublishAddress(ctx, cfg.GatewayPublicURL)
	switch {
	case err != nil:
		log.Warn("could not set the address Jellyfin announces; set Published Server URIs by hand", "err", err)
	case changed:
		log.Info("Jellyfin now announces this service's address to apps that search the network", "address", cfg.GatewayPublicURL)
	}
}

// muteMirror mutes a mirror channel for the signed-in account. Without a signed-in account, or when
// the account is not a member of the channel, there is nothing to mute and it reports why.
func muteMirror(ctx context.Context, users *tguser.Manager, channelID int64) error {
	if users == nil || !users.SignedIn() {
		return nil
	}
	return muteChannel(ctx, users, "-100"+strconv.FormatInt(channelID, 10))
}

func muteChannel(ctx context.Context, users botAccounts, channel string) error {
	ctx, err := share.Pin(ctx, users, channel)
	if err != nil {
		return err
	}
	_, err = users.Run(ctx, func(ctx context.Context, api *tg.Client) (any, error) {
		ch, err := tguser.ResolveChannelInput(ctx, api, channel)
		if err != nil {
			return nil, err
		}
		return nil, tgsetup.MuteChannel(ctx, api, ch.ID, ch.AccessHash)
	})
	return err
}
