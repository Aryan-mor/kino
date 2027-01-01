import { TelegramLink } from "@/components/telegram-link";
import { TableCell } from "@/components/ui/table";
import { ago, dateTime } from "@/lib/format";
import { t } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import type { LogEvent } from "./queries";

/** A moment as "5 min ago", with the exact time when the mouse is over it. */
export const WhenCell = ({ at }: { at: number }) => (
  <TableCell className="text-muted-foreground">
    {at > 0 ? <span title={dateTime(at)}>{ago(at)}</span> : "–"}
  </TableCell>
);

const resultOf = ({ ok, error }: LogEvent) => {
  if (ok) {
    return t("ok");
  }
  return error === "" ? t("failed") : error;
};

/** What happened, in the last columns of every log. */
export const EventCells = ({ event }: { event: LogEvent }) => (
  <>
    <WhenCell at={event.at} />
    <TableCell>{event.action}</TableCell>
    <TableCell className="max-w-xs">
      <div className="flex items-center gap-1">
        <span className="truncate" title={event.detail}>
          {event.detail}
        </span>
        {event.messageId > 0 && (
          <TelegramLink
            username={event.username}
            channelId={event.channelId}
            messageId={event.messageId}
          />
        )}
      </div>
    </TableCell>
    <TableCell
      className={cn("whitespace-normal", event.ok ? "text-muted-foreground" : "text-destructive")}
    >
      {resultOf(event)}
    </TableCell>
  </>
);
