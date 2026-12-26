import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, type ReactNode } from "react";
import { MultiSelect, type Option } from "@/components/multi-select";
import { ErrorNote, Row } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { messageOf, useAction } from "@/hooks/use-action";
import { useDraft } from "@/hooks/use-draft";
import { t } from "@/lib/i18n";
import { ask, read } from "@/lib/service";
import { FilterPart } from "./filter-part";
import { autoFilterSchema, PARTS, savedFilterSchema, type AutoFilter } from "./schema";

const Rules = () => (
  <ul className="list-disc space-y-1 ps-5 text-sm text-muted-foreground">
    <li>
      {t(
        "Each part works alone. Include only: just those. Exclude only: everything except those. Nothing: that part has no say.",
      )}
    </li>
    <li>{t("A title is added if any part with a rule accepts it.")}</li>
    <li>
      {t(
        "An excluded country is also left out when a film or series is indexed, unless somebody requested it or marked it as a favorite. The other parts only affect titles added automatically from trending.",
      )}
    </li>
    <li>
      {t("Adult titles are blocked unless you allow them below, whatever the other rules say.")}
    </li>
  </ul>
);

interface CountryExceptionsProps {
  value: string[];
  options: Option[];
  onChange: (value: string[]) => void;
}

const CountryExceptions = ({ value, options, onChange }: CountryExceptionsProps) => (
  <div className="space-y-1">
    <div className="text-sm">{t("Keep anyway when made for")}</div>
    <MultiSelect
      label={`${t("Countries")}: ${t("Keep anyway when made for")}`}
      options={options}
      value={value}
      placeholder={t("None")}
      search={t("Search")}
      empty={t("Nothing found")}
      onChange={onChange}
    />
    <p className="text-xs text-muted-foreground">
      {t(
        "For example, exclude India but keep what Netflix made there. A film counts when it came out on that service only, without a wide cinema release.",
      )}
    </p>
  </div>
);

interface AutoFilterFormProps {
  path: "/panel/auto-filter" | "/setup/auto-filter";
  saveLabel: string;
  /** Save also when nothing was changed, for a step that has to be passed. */
  alwaysSaves?: boolean;
  /** Shown before the save button. */
  actions?: ReactNode;
  /** The button stays busy until this is done. */
  onSaved: () => Promise<void> | void;
  /** Hears whether there are changes that are not saved. */
  onDirty?: (dirty: boolean) => void;
}

type LoadedFormProps = AutoFilterFormProps & {
  view: AutoFilter;
  onAnswer: (saved: Pick<AutoFilter, "configured" | "filter">) => void;
};

const LoadedForm = ({
  path,
  saveLabel,
  alwaysSaves = false,
  actions,
  onSaved,
  onDirty,
  view,
  onAnswer,
}: LoadedFormProps) => {
  const { configured, defaultGenres, filter, options } = view;
  const draft = useDraft(filter);
  const { dirty } = draft;
  const { busy, start } = useAction<"save">();
  useEffect(() => {
    onDirty?.(dirty);
  }, [dirty, onDirty]);
  const titles = {
    genres: t("Genres"),
    countries: t("Countries"),
    languages: t("Original languages"),
    networks: t("Networks and services"),
  };

  const save = async () => {
    onAnswer(await ask(path, draft.value, savedFilterSchema));
    draft.reset();
    await onSaved();
  };

  return (
    <div className="space-y-3">
      <Rules />
      {!configured && !draft.dirty && (
        <p className="text-sm">
          {t("No rules are set. Only titles with one of these genres are added: {{list}}.", {
            list: defaultGenres.join(", "),
          })}
        </p>
      )}
      {options.genresSource === "default" && (
        <p className="text-sm text-muted-foreground">
          {t("The genre list from TMDB could not be loaded, so the built-in list is shown.")}
        </p>
      )}
      {PARTS.map((part) => (
        <FilterPart
          key={part}
          title={titles[part]}
          rule={draft.value[part]}
          options={options[part]}
          onChange={(rule) => {
            draft.set({ ...draft.value, [part]: rule });
          }}
        >
          {part === "countries" && (
            <CountryExceptions
              value={draft.value.countryExceptions}
              options={options.networks}
              onChange={(countryExceptions) => {
                draft.set({ ...draft.value, countryExceptions });
              }}
            />
          )}
        </FilterPart>
      ))}
      <Row title={t("Allow adult titles")}>
        <Switch
          aria-label={t("Allow adult titles")}
          checked={draft.value.allowAdult}
          onCheckedChange={(allowAdult) => {
            draft.set({ ...draft.value, allowAdult });
          }}
        />
      </Row>
      <div className="flex justify-end gap-2">
        {actions}
        <Button
          disabled={!alwaysSaves && !draft.dirty}
          loading={busy !== null}
          onClick={() => {
            start("save", save);
          }}
        >
          {saveLabel}
        </Button>
      </div>
    </div>
  );
};

/** The rules for titles that are added by themselves. The setup uses the same form. */
export const AutoFilterForm = (props: AutoFilterFormProps) => {
  const client = useQueryClient();
  const queryKey = ["service", "auto-filter", props.path];
  const { data: view, error } = useQuery({
    queryKey,
    queryFn: () => read(props.path, autoFilterSchema),
    refetchOnWindowFocus: false,
  });
  if (error) {
    return <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  if (!view) {
    return <Skeleton className="h-64" />;
  }
  return (
    <LoadedForm
      {...props}
      view={view}
      onAnswer={(saved) => {
        client.setQueryData(queryKey, { ...view, ...saved });
      }}
    />
  );
};
