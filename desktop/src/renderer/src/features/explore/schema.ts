import { z } from "zod";
import { flag, list, number, text } from "@/lib/service-schema";

export const libraryTitlesSchema = z.object({
  items: list(z.object({ series: flag, tmdbId: number })),
});

const fileSchema = z.object({
  id: z.string(),
  /** Zero for a film. */
  season: number,
  episode: number,
  name: text,
  quality: text,
  size: number,
  seconds: number,
  addedAt: z.string(),
  /** Languages inside the file, as three-letter codes. */
  audio: list(z.string()),
  subtitles: list(z.string()),
  /** Subtitles kept beside the file. */
  extraSubtitles: list(z.string()),
  /** The file is in the library channel, so it can be deleted. */
  deletable: flag,
});

export const filesSchema = z.object({ items: list(fileSchema) });

export type LibraryFile = z.infer<typeof fileSchema>;
