/** Made-up files of the titles that are in the made-up library. */
const file = (id, name, extra = {}) => ({
  id,
  name,
  season: 0,
  episode: 0,
  quality: "1080p",
  size: 1_700_000_000,
  seconds: 7190,
  added_at: new Date().toISOString(),
  audio: ["eng"],
  subtitles: ["fas", "eng"],
  extra_subtitles: [],
  deletable: true,
  ...extra,
});

let files = {
  "movie:1": [
    file("a".repeat(32), "Sample.Film.2019.1080p.mkv"),
    file("b".repeat(32), "Sample.Film.2019.720p.mkv", { quality: "720p", size: 900_000_000 }),
  ],
  "tv:4": [
    file("c".repeat(32), "Sample.Show.S01E01.mkv", { season: 1, episode: 1 }),
    file("d".repeat(32), "Sample.Show.S01E02.mkv", { season: 1, episode: 2 }),
  ],
};

export const reads = {
  "/panel/library": () => ({
    items: Object.entries(files)
      .filter(([, list]) => list.length > 0)
      .map(([key]) => {
        const [type, id] = key.split(":");
        return { series: type === "tv", tmdbId: Number(id) };
      }),
  }),
};

export const changes = {
  "/panel/explore/files": ({ type, tmdb }) => ({ items: files[`${type}:${tmdb}`] ?? [] }),
};

/** Answers a path such as "/panel/explore/files/abc". */
export const removeFile = (pathname) => {
  const [, id] = /^\/panel\/explore\/files\/(\w+)$/.exec(pathname) ?? [];
  if (!id) {
    return undefined;
  }
  files = Object.fromEntries(
    Object.entries(files).map(([key, list]) => [key, list.filter((one) => one.id !== id)]),
  );
  return { ok: true };
};

/** Answers a path such as "/panel/explore/files/abc/stream". */
export const streamFor = (pathname) =>
  /^\/panel\/explore\/files\/\w+\/stream$/.test(pathname)
    ? () => ({ path: "/s/mock/0/1" })
    : undefined;
