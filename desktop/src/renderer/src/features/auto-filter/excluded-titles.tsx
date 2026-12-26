import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { CheckOption } from "@/components/check-option";
import { EmptyNote, Section } from "@/components/page";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { KINO_INFO_KEY, useKinoInfo } from "@/features/service/kino-info";
import { useAction } from "@/hooks/use-action";
import { joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import { ask } from "@/lib/service";
import { excludedSchema, removedSchema, type Excluded, type ExcludedTitle } from "./schema";

const PATH = "/panel/auto-filter/excluded";

/** A film and a series can have the same number on TMDB. */
const keyOf = ({ tmdb, series }: ExcludedTitle) => `${series ? "tv" : "movie"}:${tmdb}`;

const TitleOption = ({
  title,
  checked,
  onChange,
}: {
  title: ExcludedTitle;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) => (
  <CheckOption
    checked={checked}
    onChange={onChange}
    label={
      <span>
        {title.name}{" "}
        <span className="text-xs text-muted-foreground">
          {joined([
            title.year > 0 ? String(title.year) : "",
            title.series ? t("Series") : t("Movie"),
            t("{{count}} files", { count: title.files }),
            title.countries.join(", "),
          ])}
        </span>
      </span>
    }
  />
);

const Picker = ({ items, onDone }: { items: ExcludedTitle[]; onDone: () => void }) => {
  const client = useQueryClient();
  const { busy, start } = useAction<"remove">();
  const [kept, setKept] = useState(() => items.filter(({ partner }) => partner).map(keyOf));
  const picked = items.filter((title) => !kept.includes(keyOf(title)));

  const remove = async () => {
    const titles = picked.map(({ tmdb, series }) => ({ tmdb, series }));
    const { removed } = await ask(`${PATH}/remove`, { titles }, removedSchema);
    toast(t("Removed from the library: {{count}}", { count: removed }));
    onDone();
    await client.invalidateQueries({ queryKey: KINO_INFO_KEY });
  };

  return (
    <>
      <CheckOption
        label={t("Select all")}
        checked={kept.length === 0}
        onChange={(all) => {
          setKept(all ? [] : items.map(keyOf));
        }}
      />
      <div className="max-h-96 space-y-2 overflow-y-auto border-t pt-3">
        {items.map((title) => {
          const key = keyOf(title);
          return (
            <TitleOption
              key={key}
              title={title}
              checked={!kept.includes(key)}
              onChange={(on) => {
                setKept(on ? kept.filter((item) => item !== key) : [...kept, key]);
              }}
            />
          );
        })}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onDone}>
          {t("Cancel")}
        </Button>
        <Button
          variant="destructive"
          disabled={picked.length === 0}
          loading={busy !== null}
          onClick={() => {
            start("remove", remove);
          }}
        >
          {t("Remove {{count}} titles", { count: picked.length })}
        </Button>
      </DialogFooter>
    </>
  );
};

/**
 * Finds what the country rule would keep out today, and removes what the person picks. The service
 * goes by the saved rules, so it waits while `rulesChanged` is true.
 */
export const ExcludedTitles = ({ rulesChanged }: { rulesChanged: boolean }) => {
  const { data: info } = useKinoInfo();
  const { busy, start } = useAction<"check">();
  const [found, setFound] = useState<Excluded | null>(null);
  // With another media server the service removes these titles by itself.
  if (info?.standalone !== true) {
    return null;
  }
  const close = () => {
    setFound(null);
  };
  return (
    <Section
      title={t("Titles from excluded countries")}
      text={t(
        "The rules only stop new files. Here you can remove what was in the library before. The first check can take a minute or two.",
      )}
      actions={
        <Button
          variant="outline"
          disabled={rulesChanged}
          loading={busy !== null}
          onClick={() => {
            start("check", async () => {
              setFound(await ask(PATH, {}, excludedSchema));
            });
          }}
        >
          {t("Check the library")}
        </Button>
      }
    >
      {rulesChanged && <p className="text-sm">{t("Save the rules first.")}</p>}
      <Dialog
        open={found !== null}
        onOpenChange={(open) => {
          if (!open) {
            close();
          }
        }}
      >
        {found && (
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t("Titles from excluded countries")}</DialogTitle>
              <DialogDescription>
                {t(
                  "Requested titles and favorites are not listed. Untick what you want to keep. Titles that an allowed country also took part in start unticked. The files stay in the Telegram channel, but the titles do not come back by themselves when you change the rules.",
                )}
              </DialogDescription>
            </DialogHeader>
            {found.unchecked > 0 && (
              <p className="text-sm">
                {t("Could not be checked: {{count}}. Try again later.", {
                  count: found.unchecked,
                })}
              </p>
            )}
            {found.items.length === 0 ? (
              <EmptyNote>{t("Nothing found")}</EmptyNote>
            ) : (
              <Picker items={found.items} onDone={close} />
            )}
          </DialogContent>
        )}
      </Dialog>
    </Section>
  );
};
