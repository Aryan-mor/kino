import { z } from "zod";
import { flag, list, number, text } from "@/lib/service-schema";

export const REQUEST_STATUSES = [
  "waiting",
  "pending",
  "searching",
  "available",
  "failed",
  "declined",
] as const;

const status = z.enum(REQUEST_STATUSES);
const mediaType = z.enum(["movie", "tv"]);

const episodeSchema = z.object({ season: z.number(), episode: z.number() });

const requestSchema = z.object({
  id: z.number(),
  mediaType,
  tmdbId: z.number(),
  title: text,
  year: number,
  posterPath: text,
  seasons: list(z.number()),
  status,
  statusMessage: text,
  requestedBy: text,
  createdAt: z.string(),
  /** Seasons that come out later are added. */
  future: flag,
  /** Episodes that came out and are searched. */
  missing: list(episodeSchema),
  /** Episodes that were in the library. They are only searched when somebody asks again. */
  removed: list(episodeSchema),
  /** Files of this request are not in the library any more. */
  gone: flag,
  newSeasons: list(z.number()),
});

export const requestsSchema = z.object({
  items: list(requestSchema),
  approvalRequired: flag,
});

const discoveredSchema = z.object({
  mediaType,
  tmdbId: z.number(),
  title: text,
  year: number,
  overview: text,
  posterPath: text,
  inLibrary: flag,
  /** A show that lacks episodes. */
  partial: flag,
  requestStatus: status.optional(),
  /** TMDB has a season the request does not include. */
  newSeason: flag,
});

export const discoverSchema = z.object({
  items: list(discoveredSchema),
  page: number,
  pages: number,
});

/** Files Telegram has of a film, to pick another one from. */
export const filesSchema = z.object({
  items: list(
    z.object({
      id: z.string(),
      name: text,
      caption: text,
      size: number,
      quality: text,
      /** A recording of a cinema screen, or a screener. */
      cam: flag,
      /** The library holds this file already. */
      have: flag,
    }),
  ),
});

const seasonSchema = z.object({
  number: z.number(),
  episodes: number,
  /** Episodes in the library. */
  have: number,
  requested: flag,
});

/** What can be requested of a show. `requested` tells whether there is a request for it. */
export const seasonsSchema = z.object({
  items: list(seasonSchema),
  requested: flag,
  future: flag,
});

export type TelegramFile = z.infer<typeof filesSchema>["items"][number];
export type Season = z.infer<typeof seasonSchema>;
export type Seasons = z.infer<typeof seasonsSchema>;
export type Episode = z.infer<typeof episodeSchema>;
export type RequestStatus = z.infer<typeof status>;
export type MediaType = z.infer<typeof mediaType>;
export type MediaRequest = z.infer<typeof requestSchema>;
export type Discovered = z.infer<typeof discoveredSchema>;
