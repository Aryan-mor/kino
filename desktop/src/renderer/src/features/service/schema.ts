import { z } from "zod";
import { progressLineSchema } from "@/components/progress-steps";
import { flag, list, number, text } from "@/lib/service-schema";

const countersSchema = z.object({
  reads: number,
  readBytes: number,
  writes: number,
  failures: number,
  floods: number,
  running: number,
  last: number,
  waitUntil: number,
});

const botSchema = z.object({
  id: z.number(),
  name: text,
  hint: text,
  ok: flag,
  admin: flag,
  connected: flag,
  error: text,
  botTalk: text,
  inline: text,
  counters: countersSchema.nullish(),
});

const accountSchema = z.object({
  userId: z.number(),
  username: text,
  phone: text,
  connected: flag,
  admin: flag,
  premium: flag,
  maxBytes: number,
  error: text,
  busy: flag,
  progress: number,
  total: number,
});

export const MIRROR_KINDS = ["movie", "series", "music", "video"] as const;

const mirrorSchema = z.object({
  id: z.number(),
  channelId: z.number(),
  title: text,
  kinds: list(z.enum(MIRROR_KINDS)),
  error: text,
  sent: number,
  username: text,
});

const paceSchema = z.object({
  mbPerSec: number,
  restMinutes: number,
  longEveryGb: number,
  longRestMinutes: number,
  dailyGb: number,
  hours: text,
});

const trustedKeySchema = z.object({
  fingerprint: z.string(),
  own: flag,
  manual: flag,
  verified: number,
  wrong: number,
});

const sharedLibrarySchema = z.object({
  group: flag,
  deleteOriginals: flag,
  shareSubtitles: flag,
  fingerprint: text,
  error: text,
  trusted: list(trustedKeySchema),
});

const subtitleChannelSchema = z.object({
  available: flag,
  title: text,
  username: text,
  link: text,
});

const appLoginSchema = z.object({
  app: z.string(),
  path: z.string(),
  user: text,
  password: text,
  note: text,
});

/** Everything `/panel/state` says about the running service. */
export const serviceStateSchema = z.object({
  starting: flag,
  paused: flag,
  apiId: number,
  defaultApi: flag,
  channelId: number,
  channelTitle: text,
  language: text,
  uiLanguage: text,
  subdlSet: flag,
  opensubtitlesSet: flag,
  geminiSet: flag,
  telegramSearch: flag,
  autoUpdate: flag,
  indexQualities: list(z.string()),
  indexSkipCam: flag,
  senders: list(z.string()),
  local: flag,
  sources: flag,
  bots: list(botSchema),
  addresses: list(z.object({ url: z.string(), away: flag })),
  accounts: list(appLoginSchema),
  mirrors: list(mirrorSchema),
  pace: paceSchema.nullish(),
  forum: sharedLibrarySchema.nullish(),
  subtitleChannel: subtitleChannelSchema.nullish(),
  telegram: z
    .object({ sessions: list(accountSchema) })
    .nullish()
    .transform((telegram) => telegram?.sessions ?? []),
});

/** The job kind of adding a bot by its token. Only that form shows its progress. */
export const ADD_BOT_JOB = "add-bot";

/** The longer work the service does for this app, such as creating a bot. */
export const jobSchema = z.object({
  kind: text,
  running: flag,
  progress: list(progressLineSchema),
  error: text,
  result: z.object({ link: text, needsAdmin: text }).nullish(),
  owned: list(z.object({ username: z.string(), name: text })),
});

export const updateSchema = z.object({
  current: text,
  channel: text,
  latest: text,
  available: flag,
  url: text,
});

export type ServiceState = z.infer<typeof serviceStateSchema>;
export type Bot = ServiceState["bots"][number];
export type BotCounters = NonNullable<Bot["counters"]>;
export type TelegramAccount = ServiceState["telegram"][number];
export type Mirror = ServiceState["mirrors"][number];
export type MirrorKind = (typeof MIRROR_KINDS)[number];
export type SharedLibrary = NonNullable<ServiceState["forum"]>;
export type UploadPace = NonNullable<ServiceState["pace"]>;
export type Update = z.infer<typeof updateSchema>;
