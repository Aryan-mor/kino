import { RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { useRefreshRequests } from "./queries";
import type { MediaRequest } from "./schema";

/** Searches again for what is missing, and for files that were removed. */
export const AgainButton = ({ id, title, status, gone }: MediaRequest) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"again">();
  const isOpen = status !== "waiting" && status !== "declined";
  // A search that still runs must not start over, or it copies what it just copied.
  if (!isOpen || !(gone || status === "failed")) {
    return null;
  }
  return (
    <Button
      size="sm"
      variant="outline"
      aria-label={
        gone ? t("Get {{title}} again", { title }) : t("Search for {{title}} again", { title })
      }
      loading={busy !== null}
      onClick={() => {
        start("again", async () => {
          await write(`/panel/requests/${id}/again`);
          await refresh();
        });
      }}
    >
      {busy === null && <RotateCw />}
      {gone ? t("Get again") : t("Search again")}
    </Button>
  );
};
