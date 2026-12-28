import { Plus } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { create } from "@/lib/service";
import { useRefreshRequests } from "./queries";
import type { TitleRef } from "./schema";

interface RequestButtonProps {
  item: TitleRef;
  /** One season of a show. Without it the whole title is asked for. */
  season?: number;
  className?: string;
}

/** Asks for a film, a show or one season of it. */
export const RequestButton = ({ item, season, className }: RequestButtonProps) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"request">();
  const { mediaType, tmdbId, title, year, posterPath } = item;
  const request = async () => {
    const seasons = season === undefined ? {} : { seasons: [season] };
    await create("/panel/requests", { mediaType, tmdbId, title, year, posterPath, ...seasons });
    toast(t("Requested {{title}}", { title }));
    await refresh();
  };
  return (
    <Button
      size="sm"
      // A show has a row of these, one for each season, so they stay quiet.
      variant={season === undefined ? "default" : "outline"}
      className={className}
      aria-label={
        season === undefined
          ? t("Request {{title}}", { title })
          : t("Request season {{number}}", { number: season })
      }
      loading={busy !== null}
      onClick={() => {
        start("request", request);
      }}
    >
      {busy === null && <Plus />}
      {t("Request")}
    </Button>
  );
};
