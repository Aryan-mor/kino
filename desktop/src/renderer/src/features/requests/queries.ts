import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { KINO_INFO_KEY } from "@/features/service/kino-info";
import { read } from "@/lib/service";
import { discoverSchema, requestsSchema, seasonsSchema, type MediaType } from "./schema";

const REQUESTS_KEY = ["service", "requests"];

/** Every request, newest first. Read often, because a search on Telegram changes them. */
export const useRequests = () =>
  useQuery({
    queryKey: [...REQUESTS_KEY, "list"],
    queryFn: () => read("/panel/requests", requestsSchema),
    refetchInterval: 5000,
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
