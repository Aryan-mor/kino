import type { ReactNode } from "react";
import { MultiSelect, type Option } from "@/components/multi-select";
import { joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import type { FilterRule } from "./schema";

const summaryOf = ({ include, exclude }: FilterRule, options: Option[]) => {
  const names = (ids: string[]) =>
    ids.map((id) => options.find((option) => option.id === id)?.name ?? id).join(", ");
  if (include.length === 0) {
    return exclude.length === 0
      ? t("No rule")
      : t("All except: {{list}}", { list: names(exclude) });
  }
  return joined(
    [
      t("Only: {{list}}", { list: names(include) }),
      exclude.length === 0 ? "" : t("never: {{list}}", { list: names(exclude) }),
    ],
    ", ",
  );
};

interface FilterPartProps {
  title: string;
  rule: FilterRule;
  options: Option[];
  onChange: (rule: FilterRule) => void;
  /** More about this part, below its two lists. */
  children?: ReactNode;
}

/** What to include and exclude for one part, such as the genres. */
export const FilterPart = ({ title, rule, options, onChange, children }: FilterPartProps) => {
  const sides = [
    { side: "include", other: "exclude", name: t("Include"), placeholder: t("Any") },
    { side: "exclude", other: "include", name: t("Exclude"), placeholder: t("None") },
  ] as const;
  return (
    <div className="space-y-2 rounded-lg border p-3">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3">
        <h3 className="text-sm font-medium">{title}</h3>
        <span className="text-xs text-muted-foreground">{summaryOf(rule, options)}</span>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        {sides.map(({ side, other, name, placeholder }) => (
          <div key={side} className="min-w-0 space-y-1">
            <div className="text-sm">{name}</div>
            <MultiSelect
              label={`${title}: ${name}`}
              options={options}
              value={rule[side]}
              omit={rule[other]}
              placeholder={placeholder}
              search={t("Search")}
              empty={t("Nothing found")}
              onChange={(value) => {
                onChange({ ...rule, [side]: value });
              }}
            />
          </div>
        ))}
      </div>
      {children}
    </div>
  );
};
