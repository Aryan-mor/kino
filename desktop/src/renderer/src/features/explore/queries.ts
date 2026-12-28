import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";
import { useRefreshRequests } from "@/features/requests/queries";
import type { MediaType } from "@/features/requests/schema";
import { ask, read } from "@/lib/service";
import { filesSchema, libraryTitlesSchema } from "./schema";

const EXPLORE_KEY = ["service", "explore"];

/** Every film and series of the library. */
export const useLibraryTitles = () =>
  useQuery({
    queryKey: [...EXPLORE_KEY, "titles"],
    queryFn: () => read("/panel/library", libraryTitlesSchema),
    refetchInterval: 30_000,
  });

/** The files the library has of one title. A POST, because it may take longer than a read may. */
export const useTitleFiles = (mediaType: MediaType, tmdbId: number) =>
  useQuery({
    queryKey: [...EXPLORE_KEY, "files", mediaType, tmdbId],
    queryFn: () => ask("/panel/explore/files", { type: mediaType, tmdb: tmdbId }, filesSchema),
    refetchInterval: 30_000,
  });

/** Reads the library and the requests again after a file is gone. */
export const useRefreshExplore = () => {
  const client = useQueryClient();
  const refreshRequests = useRefreshRequests();
  return useCallback(
    () => Promise.all([client.invalidateQueries({ queryKey: EXPLORE_KEY }), refreshRequests()]),
    [client, refreshRequests],
  );
};
