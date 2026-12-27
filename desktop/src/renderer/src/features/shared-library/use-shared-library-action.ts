import { toast } from "sonner";
import { z } from "zod";
import { useRefreshState } from "@/features/service/queries";
import { t } from "@/lib/i18n";
import { ask } from "@/lib/service";
import { flag, text } from "@/lib/service-schema";

const answerSchema = z.object({ message: text, restart: flag });

type SharedLibraryAction =
  "group" | "originals" | "subtitles" | "recheck" | "trust_add" | "trust_remove";

const doneMessage = ({ message, restart }: z.infer<typeof answerSchema>) => {
  if (message !== "") {
    return message;
  }
  return restart ? t("Saved. Restart to use the shared library.") : t("Saved");
};

/** Changes one thing of the shared library and says what happened. */
export const useSharedLibraryAction = () => {
  const refresh = useRefreshState();
  return async (action: SharedLibraryAction, body: Record<string, unknown> = {}) => {
    toast(doneMessage(await ask(`/panel/forum/${action}`, body, answerSchema)));
    await refresh();
  };
};
