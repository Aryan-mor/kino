import { useQuery } from "@tanstack/react-query";
import { z } from "zod";
import { read } from "@/lib/service";
import { flag, list, number, text } from "@/lib/service-schema";

const eventSchema = z.object({
  id: z.number(),
  at: number,
  action: text,
  detail: text,
  ok: flag,
  error: text,
  /** The message the action was about, zero when it names none. */
  messageId: number,
  channelId: number,
  /** The public name of its channel, empty for a private one. */
  username: text,
});

const feedEventSchema = eventSchema.extend({ kind: text, actorId: number, name: text });

const feedSchema = z.object({ items: list(feedEventSchema) });
const eventPageSchema = z.object({ items: list(eventSchema), total: number, pages: number });

const seriesSchema = z.object({
  step: number,
  now: number,
  series: list(
    z.object({
      key: z.string(),
      points: list(z.object({ t: z.number(), work: number, bytes: number })),
    }),
  ),
});

export type LogEvent = z.infer<typeof eventSchema>;
export type FeedEvent = z.infer<typeof feedEventSchema>;
export type Point = z.infer<typeof seriesSchema>["series"][number]["points"][number];

/** Who did the work: a signed-in account or a bot. */
export interface Actor {
  kind: "account" | "bot";
  id: number;
}

const LIVE_MS = 3000;

/** The newest events of every account and bot. */
export const useFeed = () =>
  useQuery({
    queryKey: ["service", "activity", "all"],
    queryFn: () => read("/panel/activity?kind=all&page=1", feedSchema),
    refetchInterval: LIVE_MS,
  });

/** One page of the events of one account or bot. */
export const useEvents = ({ kind, id }: Actor, page: number) =>
  useQuery({
    queryKey: ["service", "activity", kind, id, page],
    queryFn: () => read(`/panel/activity?kind=${kind}&id=${id}&page=${page}`, eventPageSchema),
    refetchInterval: 8000,
  });

/** How much work everyone did lately, as the lines of the chart. */
export const useSeries = () =>
  useQuery({
    queryKey: ["service", "series"],
    queryFn: () => read("/panel/series", seriesSchema),
    refetchInterval: LIVE_MS,
  });
