import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { KINO_INFO_KEY } from "@/features/service/kino-info";
import { ask, read } from "@/lib/service";
import {
  discoverSchema,
  libraryFilesSchema,
  missingSchema,
  requestsSchema,
  seasonsSchema,
  type MediaType,
  type TitleRef,
} from "./schema";

const REQUESTS_KEY = ["service", "requests"];

/** Every request, newest first. Read often, because a search on Telegram changes them. */
export const useRequests = () =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "list"],
    queryFn: () => read("/panel/requests", requestsSchema),
    refetchInterval: 5000,
  });

/** The request for a title, if there is one. */
export const useRequestOf = ({ mediaType, tmdbId }: TitleRef) =>
  useRequests().data?.items.find(
    (request) => request.mediaType === mediaType && request.tmdbId === tmdbId,
  );

/** The files the library has of a title. A POST, because it may take longer than a read may. */
export const readLibraryFiles = (mediaType: MediaType, tmdbId: number) =>
  ask("/panel/explore/files", { type: mediaType, tmdb: tmdbId }, libraryFilesSchema);

export const libraryFilesKey = (mediaType: MediaType, tmdbId: number) => [
  ...REQUESTS_KEY,
  "library-files",
  mediaType,
  tmdbId,
];

export const useLibraryFiles = (mediaType: MediaType, tmdbId: number) =>
  useQuery({
    queryKey: libraryFilesKey(mediaType, tmdbId),
    queryFn: () => readLibraryFiles(mediaType, tmdbId),
    refetchInterval: 30_000,
  });

export interface Search {
  query: string;
  type: MediaType | "all";
  page: number;
}

/** Titles that match a text. Nothing is asked for an empty one. */
export const useDiscover = ({ query, type, page }: Search) =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "discover", query, type, page],
    queryFn: () => {
      const params = new URLSearchParams({ query, type, page: String(page) });
      return read(`/panel/discover?${params.toString()}`, discoverSchema);
    },
    enabled: query !== "",
    placeholderData: keepPreviousData,
    // A search on Telegram changes what a card says about its request.
    refetchInterval: 30_000,
  });

/** The films or the series of the day on TMDB. */
export const useTrending = (type: MediaType, page: number) =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "trending", type, page],
    queryFn: () => {
      const params = new URLSearchParams({ query: "", type, list: "trending", page: String(page) });
      return read(`/panel/discover?${params.toString()}`, discoverSchema);
    },
    placeholderData: keepPreviousData,
    // A search on Telegram changes what a card says about its request.
    refetchInterval: 30_000,
  });

/** The seasons of a show, read again each time somebody picks from them. */
export const useSeasons = (tmdbId: number) =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "seasons", tmdbId],
    queryFn: () => read(`/panel/shows/${tmdbId}/seasons`, seasonsSchema),
    gcTime: 0,
    // Episodes arrive while a season is open.
    refetchInterval: 30_000,
  });

/** The episodes of a season that are not here. Nothing is asked for a season that has them all. */
export const useMissingEpisodes = (tmdbId: number, season: number, wanted: boolean) =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "seasons", tmdbId, season],
    queryFn: () => read(`/panel/shows/${tmdbId}/seasons/${season}`, missingSchema),
    enabled: wanted,
    refetchInterval: 30_000,
  });

/** Reads the requests again after a change, and what is counted from them. */
export const useRefreshRequests = () => {
  const client = useQueryClient();
  return useCallback(
    () =>
      Promise.all([
        client.invalidateQueries({ queryKey: REQUESTS_KEY }),
        client.invalidateQueries({ queryKey: KINO_INFO_KEY }),
      ]),
    [client],
  );
};
