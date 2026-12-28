import { CheckOption } from "@/components/check-option";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { useRefreshRequests } from "./queries";
import type { MediaRequest } from "./schema";

/** Whether seasons that come out later are added to the request of a show. */
export const FutureOption = ({ id, future }: Pick<MediaRequest, "id" | "future">) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"save">();
  return (
    <CheckOption
      label={<span className="text-xs">{t("Also future seasons")}</span>}
      checked={future}
      disabled={busy !== null}
      onChange={(on) => {
        start("save", async () => {
          await write(`/panel/requests/${id}/future`, { future: on });
          await refresh();
        });
      }}
    />
  );
};
