import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { confirm } from "@/components/confirm";
import { EmptyNote, ErrorNote, Page } from "@/components/page";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Skeleton } from "@/components/ui/skeleton";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { messageOf, useAction } from "@/hooks/use-action";
import { useDraft } from "@/hooks/use-draft";
import { t } from "@/lib/i18n";
import { ask, read, remove } from "@/lib/service";
import { actionText, RuleCard } from "./rule-card";
import { ACTIONS, newRule, rulesSchema, type Rules } from "./schema";

const PATH = "/panel/rules";
const QUERY_KEY = ["service", "rules"];

const RuleList = ({ saved }: { saved: Rules }) => {
  const client = useQueryClient();
  const draft = useDraft(saved.rules);
  const { busy, start } = useAction<"reset" | "save">();
  const rules = draft.value;

  const save = async () => {
    client.setQueryData(QUERY_KEY, await ask(PATH, { rules }, rulesSchema));
    draft.reset();
    toast(t("Saved"));
  };

  const reset = async () => {
    const agreed = await confirm({
      title: t("Go back to the default rules?"),
      text: t("Your own rules are deleted. Kino then does everything for every file."),
      button: t("Use the defaults"),
      danger: true,
    });
    if (agreed) {
      await remove(PATH);
      await client.invalidateQueries({ queryKey: QUERY_KEY });
      draft.reset();
    }
  };

  return (
    <>
      {rules.length === 0 && (
        <EmptyNote>
          {t("There are no rules, so Kino does nothing with a file by itself.")}
        </EmptyNote>
      )}
      {rules.map((rule, index) => (
        <RuleCard
          // The rules have no name of their own, and every control in a card shows the saved value.
          key={index}
          rule={rule}
          ready={saved.actions.some(({ id, ready }) => id === rule.action && ready)}
          onChange={(changed) => {
            draft.set(rules.with(index, changed));
          }}
          onRemove={() => {
            draft.set(rules.toSpliced(index, 1));
          }}
        />
      ))}
      <div className="flex flex-wrap justify-end gap-2">
        {saved.own && (
          <Button
            variant="outline"
            disabled={busy !== null}
            onClick={() => {
              start("reset", reset);
            }}
          >
            {t("Use the defaults")}
          </Button>
        )}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="outline">{t("Add a rule")}</Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {ACTIONS.map((action) => (
              <DropdownMenuItem
                key={action}
                onSelect={() => {
                  draft.set([...rules, newRule(action)]);
                }}
              >
                {actionText(action).name}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        <Button
          disabled={!draft.dirty || busy !== null}
          loading={busy === "save"}
          onClick={() => {
            start("save", save);
          }}
        >
          {t("Save")}
        </Button>
      </div>
    </>
  );
};

const LoadedRules = () => {
  const { data, error } = useQuery({
    queryKey: QUERY_KEY,
    queryFn: () => read(PATH, rulesSchema),
    refetchOnWindowFocus: false,
  });
  if (error) {
    return <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  return data ? <RuleList saved={data} /> : <Skeleton className="h-64" />;
};

/** What Kino does with a file by itself. */
export const RulesPage = () => (
  <Page
    title={t("Rules")}
    text={t(
      "What Kino does with a file by itself. An action is done when at least one of its rules fits the file. A change applies to files that were not handled yet.",
    )}
  >
    <BuiltInOnly>{() => <LoadedRules />}</BuiltInOnly>
  </Page>
);
