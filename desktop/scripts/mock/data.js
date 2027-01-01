// Made-up answers for developing the app without a real service.

const now = () => Math.floor(Date.now() / 1000);

const LATEST = "0.5.0";
let currentVersion = "0.4.0";

/** Version the mock service reports. An update moves it to the newest one. */
export const version = () => currentVersion;

/** Puts the newest mock version in place, the way a real update does. */
export const installUpdate = () => {
  currentVersion = LATEST;
};

const job = {
  kind: "",
  running: false,
  progress: [],
  error: "",
  owned: [],
  result: null,
};

let nextBot = 4;
let nextMirror = 3;
let nextSource = 4;
let nextAccount = 503;
let botsFixed = false;

/** Latest create-bot, add-bot or create-mirror job, in the shape `/panel/jobs` answers. */
export const jobView = () => ({
  kind: job.kind,
  running: job.running,
  progress: job.progress,
  error: job.error,
  owned: job.owned,
  ...(job.result ? { result: job.result } : {}),
});

const startJob = (lines, done, kind = "", failure = null) => {
  job.kind = kind;
  job.running = true;
  job.progress = [{ text: "Starting", state: "wait" }];
  job.error = "";
  job.owned = [];
  job.result = null;
  const last = failure ? "bad" : "ok";
  lines.forEach((text, index) => {
    setTimeout(
      () => {
        job.progress = [
          ...job.progress.map((line) => (line.state === "wait" ? { ...line, state: "ok" } : line)),
          { text, state: index === lines.length - 1 ? last : "wait" },
        ];
        if (index === lines.length - 1) {
          done();
          Object.assign(job, failure);
          job.running = false;
        }
      },
      350 * (index + 1),
    );
  });
  return { ok: true };
};

const connectBots = () => {
  for (const item of state.bots) {
    item.connected = true;
    if (item.admin) {
      item.ok = true;
      item.error = "";
    }
  }
};

const bot = (id, name, extra = {}) => ({
  id,
  name,
  hint: "x4Qa",
  ok: true,
  admin: true,
  connected: true,
  bot_talk: "on",
  inline: "on",
  counters: {
    reads: 1200 * id,
    read_bytes: 1_300_000_000 * id,
    writes: 40 * id,
    failures: id === 2 ? 3 : 0,
    floods: id === 2 ? 2 : 0,
    running: id === 1 ? 1 : 0,
    last: now() - 60 * id,
  },
  ...extra,
});

const accounts = [
  {
    user_id: 501,
    username: "sample_owner",
    connected: true,
    admin: true,
    premium: true,
    max_bytes: 4_000_000_000,
    busy: true,
    progress: 700_000_000,
    total: 1_900_000_000,
  },
  {
    user_id: 502,
    phone: "+1555•••12",
    connected: false,
    admin: false,
    max_bytes: 2_000_000_000,
  },
];

const trusted = [
  { fingerprint: "a1b2 c3d4 e5f6", own: true, verified: 0 },
  { fingerprint: "9f8e 7d6c 5b4a", manual: true, verified: 12, wrong: 1 },
];

const members = [
  { user_id: 601, name: "Sam Sample", username: "sample_partner", partner: true },
  { user_id: 602, name: "Robin", partner: false },
];

const signIn = ({ phone, code, password, cancel, resend }) => {
  if (cancel) {
    return { step: "phone" };
  }
  if (resend || phone !== undefined) {
    return { step: "code", note: "The code is in the Telegram app." };
  }
  if (code !== undefined) {
    return { step: "password" };
  }
  if (password === undefined) {
    return { step: "done" };
  }
  const id = nextAccount;
  nextAccount += 1;
  state.telegram.sessions.push({
    user_id: id,
    username: `sample_${id}`,
    connected: true,
    admin: true,
    max_bytes: 2_000_000_000,
  });
  return { step: "done", user_id: id };
};

/** What `/panel/state` answers. Some requests change it. */
export const state = {
  paused: false,
  api_id: 12345,
  default_api: true,
  channel_id: 1_000_000_001,
  channel_title: "Sample library",
  language: "en,de",
  ui_language: "en",
  subdl_set: true,
  opensubtitles_set: false,
  gemini_set: false,
  telegram_search: true,
  auto_update: false,
  index_qualities: ["1080", "2k", "4k"],
  senders: ["@sample_friend", "700700700"],
  local: true,
  sources: true,
  bots: [
    bot(1, "sample_one_bot"),
    bot(2, "sample_two_bot", { bot_talk: "unknown" }),
    bot(3, "sample_three_bot", {
      admin: false,
      error: "not an admin of the channel",
      bot_talk: "not_owner",
      inline: "unknown",
    }),
  ],
  addresses: [
    { url: "http://192.168.1.20:8097" },
    { url: "http://sample-pc.example.ts.net:8097", away: true },
  ],
  accounts: [
    {
      app: "Kino",
      path: "/",
      user: "admin",
      password: "sample-password",
      note: "Type the address of this service into Fladder, Swiftfin, Findroid, Infuse or Streamyfin, and sign in there.",
    },
  ],
  mirrors: [
    {
      id: 1,
      channel_id: 1_000_000_002,
      title: "Sample films",
      kinds: ["movie", "series"],
      sent: 320,
      username: "sample_films",
    },
    {
      id: 2,
      channel_id: 1_000_000_003,
      title: "Sample music",
      kinds: ["music"],
      sent: 12,
      error: "one bot may not post",
    },
  ],
  pace: {
    mb_per_sec: 4,
    rest_minutes: 2,
    long_every_gb: 20,
    long_rest_minutes: 30,
    daily_gb: 100,
    hours: "",
  },
  subtitle_channel: { available: true },
  forum: {
    group: true,
    delete_originals: false,
    share_subtitles: false,
    fingerprint: "a1b2 c3d4 e5f6",
    trusted,
  },
  telegram: { sessions: accounts },
};

const file = (id, status, extra = {}) => ({
  id,
  name: `sample.film.${id}.1080p.mkv`,
  kind: "movie",
  title: `Sample Film ${id}`,
  year: 2000 + id,
  rel: `Movie/sample.film.${id}.1080p.mkv`,
  size: 2_100_000_000 + id * 1e8,
  status,
  ...extra,
});

const episode = (id, number, status) =>
  file(id, status, { kind: "episode", title: "Sample Show", season: 1, number });

const localFiles = {
  scanned: now() - 300,
  folders: [
    { path: String.raw`D:\Videos\Movie`, files: 4, bytes: 9e9 },
    { path: String.raw`E:\Missing`, error: "the folder is not there" },
  ],
  totals: {
    local: { count: 2, bytes: 4.4e9 },
    busy: { count: 1, bytes: 2.3e9 },
    synced: { count: 2, bytes: 4.7e9 },
    problem: { count: 1, bytes: 2.4e9 },
  },
  categories: [
    {
      id: "movies",
      label: "Films",
      groups: [
        { title: "Sample Film 1", year: 2001, files: [file(1, "local")] },
        {
          title: "Sample Film 2",
          year: 2002,
          files: [file(2, "uploading", { progress: 9e8, total: 2.3e9 })],
        },
        { title: "Sample Film 3", year: 2003, files: [file(3, "synced")] },
        {
          title: "Sample Film 4",
          year: 2004,
          files: [file(4, "problem", { state: "mismatch", note: "the size is different" })],
        },
      ],
    },
    {
      id: "shows",
      label: "Series",
      groups: [
        {
          title: "Sample Show",
          year: 2010,
          files: [episode(5, 1, "synced"), episode(6, 2, "local")],
        },
      ],
    },
  ],
};

const rules = {
  enabled: true,
  auto_add: false,
  look_back_days: 7,
  every_minutes: 30,
  min_minutes: 15,
  min_mb: 100,
  max_gb: 8,
  max_per_day: 200,
  pause_seconds: 60,
  skip_words: "trailer, sample",
  need_title: true,
};

const sourceState = {
  settings: rules,
  today: 14,
  last_pass: now() - 900,
  accounts: { total: 2, healthy: 1 },
  sources: [
    {
      id: 1,
      title: "Sample source",
      username: "sample_source",
      channel_id: 1_000_000_010,
      enabled: true,
      last_scan: now() - 900,
      copied: 88,
    },
    {
      id: 2,
      title: "Closed source",
      channel_id: 1_000_000_011,
      enabled: true,
      no_forwards: true,
      look_back_days: 3,
    },
  ],
  recent: [
    {
      name: "sample.film.1080p.mkv",
      source_id: 1,
      size: 2.1e9,
      updated: now() - 1200,
      state: "copied",
    },
    {
      name: "sample.film.480p.mkv",
      source_id: 1,
      size: 4e8,
      updated: now() - 1300,
      state: "skipped",
      detail: "480 is not a picked size",
    },
  ],
  news: {
    settings: { ...rules, enabled: false },
    channels: [],
    recent: [
      {
        url: "https://t.me/sample_bot?start=abc",
        source_id: 3,
        updated: now() - 500,
        state: "fetched",
      },
    ],
  },
};

const sources = () => sourceState;

const localBucket = (status) =>
  status === "waiting" || status === "uploading" || status === "checking" ? "busy" : status;

const eachLocalFile = (visit) => {
  for (const category of localFiles.categories) {
    for (const group of category.groups) {
      for (const item of group.files) {
        visit(item);
      }
    }
  }
};

const recountLocal = () => {
  const totals = {
    local: { count: 0, bytes: 0 },
    busy: { count: 0, bytes: 0 },
    synced: { count: 0, bytes: 0 },
    problem: { count: 0, bytes: 0 },
  };
  eachLocalFile((item) => {
    const bucket = totals[localBucket(item.status)];
    if (bucket) {
      bucket.count += 1;
      bucket.bytes += item.size;
    }
  });
  localFiles.totals = totals;
};

const dropLocalFiles = (keep) => {
  for (const category of localFiles.categories) {
    for (const group of category.groups) {
      group.files = group.files.filter(keep);
    }
    category.groups = category.groups.filter((group) => group.files.length > 0);
  }
  localFiles.categories = localFiles.categories.filter((category) => category.groups.length > 0);
  recountLocal();
};

const homeVideos = {
  channel: 1_000_000_020,
  title: "Sample home videos",
  folders: [{ path: String.raw`D:\Home\Videos`, files: 2 }],
  files: [
    { name: "holiday.mp4", status: "sent" },
    { name: "birthday.mp4", status: "waiting", note: "after the film uploads" },
  ],
};

const autoFilter = {
  filter: { allow_adult: false, genres: { include: ["18"], exclude: ["27"] } },
  configured: true,
  default_genres: ["Drama", "Comedy"],
  options: {
    genres: [
      { id: "18", name: "Drama" },
      { id: "27", name: "Horror" },
      { id: "35", name: "Comedy" },
    ],
    genres_source: "tmdb",
    countries: [
      { id: "DE", name: "Germany" },
      { id: "JP", name: "Japan" },
    ],
    languages: [
      { id: "de", name: "German" },
      { id: "ja", name: "Japanese" },
    ],
    networks: [{ id: "1", name: "Sample Network" }],
  },
};

let excludedTitles = [
  { tmdb: 1, series: false, name: "Sample Film", year: 2025, countries: ["JP"], files: 2 },
  { tmdb: 1, series: true, name: "Sample Show", year: 2024, countries: ["JP"], files: 12 },
  {
    tmdb: 2,
    series: false,
    name: "Shared Film",
    year: 2023,
    countries: ["US", "JP"],
    partner: true,
    files: 1,
  },
];

const events = () =>
  Array.from({ length: 12 }, (_, index) => ({
    id: index + 1,
    at: now() - index * 45,
    action: index % 3 === 0 ? "forward" : "edit caption",
    detail: `message ${1000 + index}`,
    channel_id: 1234567890,
    message_id: 1000 + index,
    ok: index !== 4,
    error: index === 4 ? "FLOOD_WAIT (23)" : undefined,
    kind: index % 2 === 0 ? "bot" : "account",
    actor_id: index % 2 === 0 ? 1 : 501,
    name: index % 2 === 0 ? "sample_one_bot" : "@sample_owner",
  }));

const STEP = 5;

const series = () => {
  const end = now();
  const wave = (offset) =>
    Array.from({ length: 60 }, (_, index) => {
      const t = end - (59 - index) * STEP;
      const work = Math.max(0, Math.round(8 + 8 * Math.sin((t + offset) / 25)));
      return { t, work, bytes: work * 1_048_576 };
    });
  return {
    step: STEP,
    window: 300,
    now: end,
    series: [
      { key: "bot:1", points: wave(0) },
      { key: "bot:2", points: wave(40) },
      { key: "account:501", points: wave(90) },
    ],
  };
};

/** The answers to reading, by path. */
export const reads = {
  "/panel/state": () => state,
  "/panel/jobs": jobView,
  "/panel/update": () => ({
    current: currentVersion,
    channel: "stable",
    latest: LATEST,
    available: currentVersion !== LATEST,
    url: "https://github.com/Aryan-mor/kino/releases",
  }),
  "/panel/home": () => homeVideos,
  "/panel/local": () => localFiles,
  "/panel/sources": sources,
  "/panel/auto-filter": () => autoFilter,
  "/panel/activity": () => ({ items: events(), total: 120, page: 1, pages: 3 }),
  "/panel/series": series,
};

/** The answers to a change, by path. Every other change is only accepted. */
export const changes = {
  "/panel/automation": ({ paused }) => {
    state.paused = paused;
    return { ok: true };
  },
  "/panel/senders": ({ senders }) => {
    state.senders = senders;
    return { ok: true, senders };
  },
  "/panel/bots/mode": ({ id, mode }) => {
    const item = state.bots.find((entry) => entry.id === id);
    if (item) {
      item[mode] = "on";
    }
    return { ok: true };
  },
  "/panel/bots": ({ add, remove, make_admin: makeAdmin }) => {
    if (add) {
      const id = Number(String(add).split(":")[0]);
      // A token that starts with 9 is a bot that is not an admin yet.
      if (String(add).startsWith("9") && !makeAdmin) {
        const name = `@bot_${id}`;
        return startJob(
          ["Connecting the bot to Telegram and looking for the library channel"],
          () => undefined,
          "add-bot",
          { error: `${name}: is not an admin of the channel`, result: { needs_admin: name } },
        );
      }
      return startJob(
        [
          "Connecting the bot to Telegram and looking for the library channel",
          `@bot_${id} is an admin of the library channel`,
          "Token saved. Restart to connect the bot.",
        ],
        () => {
          if (Number.isFinite(id) && id > 0 && !state.bots.some((item) => item.id === id)) {
            state.bots.push(bot(id, `bot_${id}`, { connected: false, ok: false, admin: false }));
          }
        },
        "add-bot",
      );
    }
    if (remove) {
      state.bots = state.bots.filter((item) => item.id !== remove);
    }
    return { ok: true, restart: true };
  },
  "/panel/settings": (body) => {
    if (body.channel) {
      state.channel_title = String(body.channel);
    }
    if (body.language !== undefined) {
      state.language = body.language;
    }
    if (body.subdl !== undefined) {
      state.subdl_set = body.subdl !== "";
    }
    if (body.opensubtitles !== undefined) {
      state.opensubtitles_set = body.opensubtitles !== "";
    }
    if (body.gemini !== undefined) {
      state.gemini_set = body.gemini !== "";
    }
    if (body.api_id) {
      state.api_id = Number(body.api_id);
      state.default_api = false;
    }
    return { ok: true, restart: true };
  },
  "/panel/restart": () => {
    connectBots();
    return { ok: true };
  },
  "/panel/update": () => {
    installUpdate();
    connectBots();
    return { ok: true };
  },
  "/panel/ui-language": ({ language }) => {
    state.ui_language = language;
    return { ok: true, language };
  },
  "/panel/search": ({ on }) => {
    state.telegram_search = on;
    return { ok: true };
  },
  "/panel/auto-update": ({ on }) => {
    state.auto_update = on;
    return { ok: true };
  },
  "/panel/index-quality": ({ qualities }) => {
    state.index_qualities = qualities ?? [];
    return { ok: true, qualities: state.index_qualities };
  },
  "/panel/bots/create": ({ count }) => {
    const n = Math.min(3, Math.max(1, Number(count) || 1));
    return startJob(
      Array.from({ length: n }, (_, index) => `Making bot ${index + 1}`),
      () => {
        for (let index = 0; index < n; index += 1) {
          const id = nextBot;
          nextBot += 1;
          state.bots.push(
            bot(id, `sample_new_bot_${id}`, { connected: false, ok: false, admin: true }),
          );
        }
      },
    );
  },
  "/panel/bots/reuse": ({ usernames }) =>
    startJob(["Reusing selected bots"], () => {
      for (const name of usernames ?? []) {
        const id = nextBot;
        nextBot += 1;
        state.bots.push(
          bot(id, String(name).replace(/^@/, ""), { connected: false, ok: false, admin: true }),
        );
      }
      job.owned = [];
    }),
  "/panel/mirrors/create": ({ title, username, kinds, public: isPublic }) =>
    startJob(["Creating the channel", "Making bots admins"], () => {
      const id = nextMirror;
      nextMirror += 1;
      const name = username || `sample_mirror_${id}`;
      state.mirrors.push({
        id,
        channel_id: 1_000_000_100 + id,
        title: title || `Mirror ${id}`,
        kinds: kinds ?? ["movie"],
        sent: 0,
        ...(isPublic === false ? {} : { username: name }),
      });
      job.result = { link: isPublic === false ? "" : `https://t.me/${name}` };
    }),
  "/panel/subtitle-channel/create": () =>
    startJob(["Creating the channel", "Choosing a public name"], () => {
      state.subtitle_channel = {
        available: true,
        title: "Subtitles",
        username: "sample_subtitles",
        link: "https://t.me/sample_subtitles",
      };
      job.result = { link: "https://t.me/sample_subtitles" };
    }),
  "/panel/subtitle-channel/remove": () => {
    state.subtitle_channel = { available: true };
    return { ok: true };
  },
  "/panel/mirrors/visibility": ({ id, public: isPublic }) => {
    const mirror = state.mirrors.find((item) => item.id === id);
    if (mirror) {
      if (isPublic) {
        mirror.username = mirror.username || `sample_mirror_${id}`;
      } else {
        delete mirror.username;
      }
    }
    return { ok: true };
  },
  "/panel/mirrors/save": ({ id, kinds }) => {
    const mirror = state.mirrors.find((item) => item.id === id);
    if (mirror) {
      mirror.kinds = kinds;
    }
    return { ok: true };
  },
  "/panel/mirrors/remove": ({ id }) => {
    state.mirrors = state.mirrors.filter((item) => item.id !== id);
    return { ok: true };
  },
  "/panel/mirrors/admin": () => ({ ok: true }),
  "/panel/mirrors/add": ({ channel, kinds }) => {
    const id = nextMirror;
    nextMirror += 1;
    state.mirrors.push({
      id,
      channel_id: 1_000_000_100 + id,
      title: String(channel || `Mirror ${id}`),
      kinds: kinds ?? ["movie"],
      sent: 0,
    });
    return { ok: true };
  },
  "/panel/mirrors/check": ({ fix, bot: only }) => {
    if (fix) {
      botsFixed = true;
      for (const item of state.bots) {
        if (item.connected && (!only || item.id === only)) {
          item.admin = true;
          item.ok = true;
          item.error = "";
        }
      }
      for (const mirror of state.mirrors) {
        delete mirror.error;
      }
    }
    return botsFixed
      ? {
          ok: true,
          fixed: fix ? 1 : 0,
          bots: [
            { id: 1, name: "@sample_one_bot", state: "ok" },
            { id: 3, name: "@sample_three_bot", state: "ok" },
          ],
        }
      : {
          ok: false,
          fixed: 0,
          bots: [
            { id: 1, name: "@sample_one_bot", state: "ok" },
            { id: 3, name: "@sample_three_bot", state: "missing", detail: "add it as an admin" },
          ],
        };
  },
  "/panel/forum/trust_lookup": () => ({ fingerprint: "1111 2222 3333" }),
  "/panel/forum/group": ({ on }) => {
    state.forum.group = on;
    return { message: "", restart: true };
  },
  "/panel/forum/subtitles": ({ on }) => {
    state.forum.share_subtitles = on;
    return { ok: true };
  },
  "/panel/forum/originals": ({ on }) => {
    state.forum.delete_originals = on;
    return { message: "", restart: false };
  },
  "/panel/forum/recheck": () => ({ message: "Running.", restart: false }),
  "/panel/forum/trust_add": ({ fingerprint, username }) => {
    const key = fingerprint || username;
    if (key && !trusted.some((item) => item.fingerprint === key)) {
      trusted.push({ fingerprint: key, manual: true, verified: 0 });
    }
    return { message: "", restart: false };
  },
  "/panel/forum/trust_remove": ({ fingerprint }) => {
    const index = trusted.findIndex((item) => item.fingerprint === fingerprint);
    if (index >= 0) {
      trusted.splice(index, 1);
    }
    return { message: "", restart: false };
  },
  "/panel/accounts/login": signIn,
  "/panel/share/login": signIn,
  "/panel/share/invite": () => ({
    link: "https://t.me/+SampleInvite",
    channel: "https://t.me/c/1000000001/1",
  }),
  "/panel/share/members": () => ({ members }),
  "/panel/share/admit": ({ user_id }) => {
    members.find((member) => member.user_id === user_id).partner = true;
    return { ok: true };
  },
  "/panel/share/own-bots": () => ({
    bots: [
      { username: "sample_spare_bot", name: "Spare", in_channel: false },
      { username: "sample_ready_bot", name: "Ready", in_channel: true },
    ],
  }),
  "/panel/share/switch": () =>
    startJob(["Both accounts are in the channel", "Making the bots", "The bots are admins"], () => {
      state.bots = [4, 5].map((id) => bot(id, `sample_new_bot_${id}`, { connected: false }));
    }),
  "/panel/accounts/logout": ({ user_id }) => {
    state.telegram.sessions = state.telegram.sessions.filter((item) => item.user_id !== user_id);
    return { ok: true };
  },
  "/panel/accounts/pace": (pace) => {
    state.pace = { ...state.pace, ...pace };
    return { ok: true };
  },
  "/panel/sources/discover": ({ page }) => ({
    page,
    pages: 2,
    items: [{ n: 1, ref: "@sample_channel", score: 12, members: 5400, title: "Sample channel" }],
  }),
  "/panel/sources/settings": (body) => {
    Object.assign(sourceState.settings, body);
    return { ok: true };
  },
  "/panel/sources/news": ({ enabled }) => {
    sourceState.news.settings.enabled = enabled;
    return { ok: true };
  },
  "/panel/sources/news_settings": (body) => {
    Object.assign(sourceState.news.settings, body);
    return { ok: true };
  },
  "/panel/sources/add": ({ channel }) => {
    const id = nextSource;
    nextSource += 1;
    sourceState.sources.push({
      id,
      title: String(channel),
      username: String(channel).replace(/^@/, ""),
      channel_id: 1_000_000_010 + id,
      enabled: true,
      copied: 0,
    });
    return { source: { no_forwards: false } };
  },
  "/panel/sources/news_add": ({ channel }) => {
    const id = nextSource;
    nextSource += 1;
    sourceState.news.channels.push({
      id,
      title: String(channel),
      username: String(channel).replace(/^@/, ""),
      channel_id: 1_000_000_010 + id,
      enabled: true,
    });
    return { source: { no_forwards: false } };
  },
  "/panel/sources/remove": ({ id }) => {
    sourceState.sources = sourceState.sources.filter((item) => item.id !== id);
    return { ok: true };
  },
  "/panel/sources/news_remove": ({ id }) => {
    sourceState.news.channels = sourceState.news.channels.filter((item) => item.id !== id);
    return { ok: true };
  },
  "/panel/sources/pause": ({ id, enabled }) => {
    const source = sourceState.sources.find((item) => item.id === id);
    if (source) {
      source.enabled = enabled ?? !source.enabled;
    }
    return { ok: true };
  },
  "/panel/sources/news_pause": ({ id, enabled }) => {
    const source = sourceState.news.channels.find((item) => item.id === id);
    if (source) {
      source.enabled = enabled ?? !source.enabled;
    }
    return { ok: true };
  },
  "/panel/sources/lookback": ({ id, days, look_back_days }) => {
    const source = sourceState.sources.find((item) => item.id === id);
    if (source) {
      source.look_back_days = days ?? look_back_days;
    }
    return { ok: true };
  },
  "/panel/sources/news_lookback": ({ id, days, look_back_days }) => {
    const source = sourceState.news.channels.find((item) => item.id === id);
    if (source) {
      source.look_back_days = days ?? look_back_days;
    }
    return { ok: true };
  },
  "/panel/sources/strict": ({ id, strict }) => {
    const source = sourceState.sources.find((item) => item.id === id);
    if (source) {
      source.strict = strict;
    }
    return { ok: true };
  },
  "/panel/sources/news_strict": ({ id, strict }) => {
    const source = sourceState.news.channels.find((item) => item.id === id);
    if (source) {
      source.strict = strict;
    }
    return { ok: true };
  },
  "/panel/sources/check": () => ({ ok: true }),
  "/panel/sources/rescan": () => ({ ok: true }),
  "/panel/sources/discover_add": ({ ref, tag }) => {
    const id = nextSource;
    nextSource += 1;
    const channel = {
      id,
      title: String(ref),
      username: String(ref).replace(/^@/, ""),
      channel_id: 1_000_000_010 + id,
      enabled: true,
      copied: 0,
    };
    if (tag === "news") {
      sourceState.news.channels.push(channel);
    } else {
      sourceState.sources.push(channel);
    }
    return { ok: true };
  },
  "/panel/home/sync": () => ({ queued: 1 }),
  "/panel/home/channel": ({ channel }) => {
    homeVideos.channel = 1_000_000_020;
    homeVideos.title = String(channel);
    return { ok: true, restart: true };
  },
  "/panel/home/folder": ({ path, remove }) => {
    const folder = String(path ?? "");
    if (remove) {
      homeVideos.folders = homeVideos.folders.filter((item) => item.path !== folder);
    } else if (folder !== "") {
      homeVideos.folders.push({ path: folder, files: 0 });
    }
    return { ok: true };
  },
  "/panel/local/upload": ({ ids }) => {
    const want = new Set(ids ?? []);
    let done = 0;
    let bytes = 0;
    let skipped = 0;
    eachLocalFile((item) => {
      if (!want.has(item.id)) {
        return;
      }
      if (item.status === "local" || item.status === "problem") {
        item.status = "waiting";
        item.state = "";
        item.note = "";
        done += 1;
        bytes += item.size;
      } else {
        skipped += 1;
      }
    });
    recountLocal();
    return { done, bytes, skipped };
  },
  "/panel/local/delete": ({ ids }) => {
    const want = new Set(ids ?? []);
    let done = 0;
    let bytes = 0;
    dropLocalFiles((item) => {
      if (want.has(item.id) && item.status === "synced") {
        done += 1;
        bytes += item.size;
        return false;
      }
      return true;
    });
    return { done, bytes, skipped: 0, errors: [] };
  },
  "/panel/local/scan": () => {
    localFiles.scanned = now();
    return { ok: true };
  },
  "/panel/local/cancel": ({ ids }) => {
    const want = new Set(ids ?? []);
    eachLocalFile((item) => {
      if (want.has(item.id) && (item.status === "waiting" || item.status === "problem")) {
        item.status = "local";
        item.state = "";
        item.note = "";
      }
    });
    recountLocal();
    return { ok: true };
  },
  "/panel/local/folder": ({ add, remove }) => {
    if (add) {
      localFiles.folders.push({ path: add, files: 0, bytes: 0 });
    }
    if (remove) {
      localFiles.folders = localFiles.folders.filter((item) => item.path !== remove);
    }
    return { ok: true };
  },
  "/panel/auto-filter": (filter) => {
    autoFilter.filter = filter;
    autoFilter.configured = true;
    return { filter, configured: true };
  },
  "/panel/auto-filter/excluded": () => ({ items: excludedTitles, unchecked: 1 }),
  "/panel/auto-filter/excluded/remove": ({ titles }) => {
    const picked = (item) =>
      titles.some(({ tmdb, series }) => tmdb === item.tmdb && series === item.series);
    const before = excludedTitles.length;
    excludedTitles = excludedTitles.filter((item) => !picked(item));
    return { removed: before - excludedTitles.length };
  },
};
