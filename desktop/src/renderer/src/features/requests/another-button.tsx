import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { useRefreshRequests } from "./queries";
import type { Discovered } from "./schema";

/**
 * Puts a film that is in the library back into searching, until a new file of it arrives. For when
 * the one there is bad and nothing better is on Telegram yet.
 */
export const AnotherButton = ({ tmdbId, title }: Pick<Discovered, "tmdbId" | "title">) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"another">();
  return (
    <Button
      size="sm"
      variant="outline"
      aria-label={t("Find a new version of {{title}}", { title })}
      loading={busy !== null}
      onClick={() => {
        start("another", async () => {
          await write(`/panel/movies/${String(tmdbId)}/another`);
          toast(t("Searching for a new version of {{title}}. The one you have stays.", { title }));
          await refresh();
        });
      }}
    >
      {busy === null && <RefreshCw />}
      {t("Find a new version")}
    </Button>
  );
};
