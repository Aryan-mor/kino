import { CheckGroup } from "@/components/check-option";
import { MultiSelect } from "@/components/multi-select";
import { Notice } from "@/components/notice";
import { Row, Section } from "@/components/page";
import { SelectField } from "@/components/select-field";
import { Button } from "@/components/ui/button";
import { qualityOptions } from "@/features/channel/index-quality";
import { t } from "@/lib/i18n";
import { SUBTITLE_LANGUAGES } from "@/lib/subtitle-languages";
import type { Rule, RuleAction } from "./schema";

/** The select does not take an empty value. */
const EVERY_TITLE = "all";

export const actionText = (action: RuleAction): { name: string; when: string; missing: string } => {
  switch (action) {
    case "find_subtitle":
      return {
        name: t("Find a subtitle"),
        when: t("When a file is added"),
        missing: t("This needs a subtitle language. Pick one under Subtitles."),
      };
    case "translate_subtitle":
      return {
        name: t("Translate an English subtitle"),
        when: t("When no subtitle was found for a favorite or a request"),
        missing: t("This needs a subtitle language other than English and a Gemini key."),
      };
    case "extract_subtitles":
      return {
        name: t("Keep the subtitles inside the video"),
        when: t("When a file is added"),
        missing: t("This needs ffprobe, and a SUBTITLE_EXTRACT_MB_PER_SEC above 0."),
      };
  }
};

interface RuleCardProps {
  rule: Rule;
  /** False when a setting is missing, so the rule does nothing. */
  ready: boolean;
  onChange: (rule: Rule) => void;
  onRemove: () => void;
}

/** One rule: when it applies, to which files, and what is done. */
export const RuleCard = ({ rule, ready, onChange, onRemove }: RuleCardProps) => {
  const { name, when, missing } = actionText(rule.action);
  const setWhen = (change: Partial<Rule["when"]>) => {
    onChange({ ...rule, when: { ...rule.when, ...change } });
  };
  return (
    <Section
      title={name}
      text={when}
      actions={
        <Button size="sm" variant="outline" onClick={onRemove}>
          {t("Remove")}
        </Button>
      }
    >
      {!ready && <Notice>{missing}</Notice>}
      <Row title={t("Titles")}>
        <SelectField
          label={t("Titles")}
          value={rule.when.titles === "" ? EVERY_TITLE : rule.when.titles}
          choices={[
            { value: EVERY_TITLE, label: t("All") },
            { value: "movies", label: t("Movies") },
            { value: "series", label: t("Series") },
          ]}
          onChange={(titles) => {
            setWhen({ titles: titles === EVERY_TITLE ? "" : titles });
          }}
        />
      </Row>
      <Row title={t("Picture sizes")} text={t("None picked means every size.")}>
        <CheckGroup
          options={qualityOptions()}
          value={rule.when.qualities}
          onChange={(qualities) => {
            setWhen({ qualities });
          }}
        />
      </Row>
      {rule.action === "extract_subtitles" && (
        <div className="space-y-1">
          <div className="text-sm font-medium">{t("Except these languages")}</div>
          <MultiSelect
            label={t("Except these languages")}
            options={SUBTITLE_LANGUAGES}
            value={rule.skipLanguages}
            onChange={(skipLanguages) => {
              onChange({ ...rule, skipLanguages });
            }}
            placeholder={t("None")}
            search={t("Search languages")}
            empty={t("No language")}
          />
        </div>
      )}
    </Section>
  );
};
