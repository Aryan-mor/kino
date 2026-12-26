import { z } from "zod";
import { flag, list, text } from "@/lib/service-schema";

export const ACTIONS = ["find_subtitle", "translate_subtitle", "extract_subtitles"] as const;

const actionSchema = z.enum(ACTIONS);

const ruleSchema = z.object({
  action: actionSchema,
  when: z.object({ titles: text, qualities: list(z.string()) }),
  skipLanguages: list(z.string()),
});

export const rulesSchema = z.object({
  rules: list(ruleSchema),
  own: flag,
  actions: list(z.object({ id: actionSchema, ready: flag })),
});

export type Rules = z.infer<typeof rulesSchema>;
export type Rule = z.infer<typeof ruleSchema>;
export type RuleAction = Rule["action"];

/** A rule for every file, as a start. */
export const newRule = (action: RuleAction): Rule => ({
  action,
  when: { titles: "", qualities: [] },
  skipLanguages: [],
});
