import { state } from "./data.js";

const SEARCH_MS = 6000;

const titles = [
  { mediaType: "movie", tmdbId: 1, title: "Sample Film", year: 2019, inLibrary: true },
  { mediaType: "movie", tmdbId: 2, title: "Another Sample Film", year: 2022 },
  { mediaType: "movie", tmdbId: 3, title: "A Film Nobody Posted", year: 1987 },
  { mediaType: "tv", tmdbId: 4, title: "Sample Show", year: 2021, inLibrary: true, partial: true },
  { mediaType: "tv", tmdbId: 5, title: "Another Sample Show", year: 2024 },
].map((title) => ({ inLibrary: false, partial: false, overview: "A made-up title.", ...title }));

let nextId = 6;

const request = (id, { mediaType, tmdbId, title, year }, status, extra = {}) => ({
  id,
  mediaType,
  tmdbId,
  title,
  year,
  seasons: mediaType === "tv" ? [1, 2] : [],
  status,
  requestedBy: "admin",
  future: false,
  missing: [],
  removed: [],
  newSeasons: [],
  createdAt: new Date(Date.now() - id * 86_400_000).toISOString(),
  ...extra,
});

let approvalRequired = false;

let requests = [
  request(5, titles[4], "waiting", { requestedBy: "guest" }),
  request(1, titles[1], "searching"),
  request(2, titles[3], "available", {
    gone: true,
    removed: [{ season: 1, episode: 4 }],
    newSeasons: [3],
  }),
  request(3, titles[0], "available"),
  request(4, titles[2], "failed", { statusMessage: "Nothing was found on Telegram." }),
];

const countOf = (status) => requests.filter((item) => item.status === status).length;

const counts = () => ({
  total: requests.length,
  pending: countOf("pending"),
  searching: countOf("searching"),
  available: countOf("available"),
  failed: countOf("failed"),
});

const localUrl = "http://localhost:8097";

const discover = (params) => {
  const query = (params.get("query") ?? "").toLowerCase();
  const type = params.get("type");
  const items = titles
    .filter(({ title }) => title.toLowerCase().includes(query))
    .filter(({ mediaType }) => type === "all" || mediaType === type)
    .map((title) => ({
      ...title,
      requestStatus: requests.find(({ tmdbId }) => tmdbId === title.tmdbId)?.status,
      newSeason: requests.some(
        ({ tmdbId, newSeasons }) => tmdbId === title.tmdbId && newSeasons.length > 0,
      ),
    }));
  return { items, page: 1, pages: 1 };
};

export const reads = {
  "/panel/kino-info": () => ({
    standalone: true,
    localUrl,
    lanUrls: state.addresses.map(({ url }) => url),
    adminId: "u1",
    adminUsername: "admin",
    adminPassword: "kino-sample-9f2k",
    tmdbConfigured: true,
    library: { movies: 214, shows: 38, episodes: 912 },
    requests: counts(),
    cache: { usedBytes: 18_400_000_000, limitBytes: 50_000_000_000 },
  }),
  "/panel/requests": () => ({ items: requests, counts: counts(), approvalRequired }),
  "/panel/cache": () => ({
    used_bytes: 3_100_000_000,
    limit_bytes: 4_294_967_296,
    expire_days: 14,
    titles: [
      {
        id: "movie:Heat (1995)",
        kind: "movie",
        name: "Heat (1995)",
        bytes: 2_000_000_000,
        last_used: 1_790_000_000,
      },
      {
        id: "show:Dark",
        kind: "show",
        name: "Dark",
        bytes: 1_100_000_000,
        last_used: 1_795_000_000,
      },
    ],
  }),
  "/panel/discover": discover,
};

/** The first two episodes are here, and the last two did not air yet. */
const lacking = () => ({
  items: [3, 4, 5, 6, 7, 8].map((number) => ({
    number,
    name: `Sample Episode ${number}`,
    aired: number <= 6,
  })),
});

/** The first season lacks some, to show the episodes that are missing. */
const episodesHere = (number, made) => {
  if (number === 1) {
    return 2;
  }
  return made?.seasons.includes(number) ? 8 : 0;
};

/** Answers a path such as "/panel/shows/4/seasons", or one season of it. */
export const seasonsFor = (pathname) => {
  if (/^\/panel\/shows\/\d+\/seasons\/\d+$/.test(pathname)) {
    return lacking;
  }
  const [, id] = /^\/panel\/shows\/(\d+)\/seasons$/.exec(pathname) ?? [];
  if (!id) {
    return undefined;
  }
  return () => {
    const made = requests.find(({ tmdbId }) => tmdbId === Number(id));
    const items = [1, 2, 3].map((number) => ({
      number,
      episodes: 8,
      have: episodesHere(number, made),
      requested: made?.seasons.includes(number) ?? false,
    }));
    return { items, requested: made !== undefined, future: made?.future ?? false };
  };
};

export const changes = {
  "/panel/requests/approval": ({ required }) => {
    approvalRequired = required;
    return { ok: true };
  },
  "/panel/cache/clear": () => ({ freed_bytes: 1_000_000_000 }),
  "/panel/requests": (wanted) => {
    const old = requests.find(({ tmdbId }) => tmdbId === wanted.tmdbId);
    const picked = Array.isArray(wanted.seasons) ? wanted.seasons : [];
    const made = request(nextId, wanted, "searching", {
      createdAt: new Date().toISOString(),
      seasons: [...new Set([...(old?.seasons ?? []), ...picked])].toSorted(),
      future: wanted.future ?? false,
    });
    nextId += 1;
    requests = [made, ...requests.filter(({ tmdbId }) => tmdbId !== wanted.tmdbId)];
    setTimeout(() => {
      made.status = "available";
    }, SEARCH_MS);
    return made;
  },
};

/** Answers a path such as "/panel/movies/4/files", "…/take" or "…/another". */
export const filesFor = (pathname) => {
  const [, id, verb] = /^\/panel\/movies\/(\d+)\/(files|take|another)$/.exec(pathname) ?? [];
  if (!verb) {
    return undefined;
  }
  if (verb === "another") {
    return () => {
      const made = requests.find(({ tmdbId }) => tmdbId === Number(id));
      if (made) {
        made.status = "searching";
      }
      return { ok: true };
    };
  }
  const file = (id, name, size, more) => ({ id, name, size, caption: "", quality: "", ...more });
  const items = [
    file("1-1", "Film.2026.1080p.WEB-DL.mkv", 2_400_000_000, { quality: "1080" }),
    file("1-2", "Film.2026.HDCAM.mkv", 1_100_000_000, { cam: true }),
    file("1-3", "Film.2026.720p.mkv", 900_000_000, { quality: "720", have: true }),
  ];
  return () => (verb === "files" ? { items } : { ok: true });
};

/** Answers a path such as "/panel/requests/3/approve", "/panel/requests/3/again" or "…/future". */
export const decisionFor = (pathname) => {
  const [, id, verb] =
    /^\/panel\/requests\/(\d+)\/(approve|decline|again|future)$/.exec(pathname) ?? [];
  if (!verb) {
    return undefined;
  }
  return ({ future }) => {
    const made = requests.find((item) => item.id === Number(id));
    if (made && verb === "future") {
      made.future = future;
    } else if (made && verb === "again") {
      Object.assign(made, { status: "searching", gone: false, missing: made.removed, removed: [] });
    } else if (made) {
      made.status = verb === "approve" ? "searching" : "declined";
    }
    return { ok: true };
  };
};

/** Deletes the request a path such as "/panel/requests/3" names. */
export const removeRequest = (pathname) => {
  const id = Number(pathname.split("/").at(-1));
  requests = requests.filter((item) => item.id !== id);
  return { ok: true };
};
