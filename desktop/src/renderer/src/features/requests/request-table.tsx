import { Check, Plus, RotateCw, Trash2, X } from "lucide-react";
import { toast } from "sonner";
import { CheckOption } from "@/components/check-option";
import { confirm } from "@/components/confirm";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useAction } from "@/hooks/use-action";
import { day, joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import { remove, write } from "@/lib/service";
import { AnotherButton } from "./another-button";
import { useRefreshRequests } from "./queries";
import { RequestStatusBadge } from "./request-status";
import type { Episode, MediaRequest } from "./schema";
import { SeasonDialog } from "./season-dialog";
import { kindAndYear, Poster, TmdbActions } from "./title";

const DeleteButton = ({ id, title }: Pick<MediaRequest, "id" | "title">) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"delete">();
  const deleteRequest = async () => {
    const agreed = await confirm({
      title: t("Delete this request?"),
      text: t("{{title}} is no longer searched. Files in the library stay.", { title }),
      button: t("Delete"),
      danger: true,
    });
    if (agreed) {
      await remove(`/panel/requests/${id}`);
      toast(t("Request deleted"));
      await refresh();
    }
  };
  return (
    <Button
      size="icon"
      variant="ghost"
      aria-label={t("Delete the request for {{title}}", { title })}
      loading={busy !== null}
      onClick={() => {
        start("delete", deleteRequest);
      }}
    >
      {busy === null && <Trash2 />}
    </Button>
  );
};

/** Approves a request that waits or was declined, and declines one that waits. */
const DecisionButtons = ({ id, title, status }: Pick<MediaRequest, "id" | "title" | "status">) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"approve" | "decline">();
  const decide = (verb: "approve" | "decline") => {
    start(verb, async () => {
      await write(`/panel/requests/${id}/${verb}`);
      await refresh();
    });
  };
  if (status !== "waiting" && status !== "declined") {
    return null;
  }
  return (
    <>
      <Button
        size="icon"
        variant="ghost"
        aria-label={t("Approve the request for {{title}}", { title })}
        loading={busy === "approve"}
        disabled={busy !== null}
        onClick={() => {
          decide("approve");
        }}
      >
        {busy !== "approve" && <Check />}
      </Button>
      {status === "waiting" && (
        <Button
          size="icon"
          variant="ghost"
          aria-label={t("Decline the request for {{title}}", { title })}
          loading={busy === "decline"}
          disabled={busy !== null}
          onClick={() => {
            decide("decline");
          }}
        >
          {busy !== "decline" && <X />}
        </Button>
      )}
    </>
  );
};

const twoDigits = (value: number) => String(value).padStart(2, "0");

const codes = (episodes: Episode[]) =>
  episodes.map(({ season, episode }) => `S${twoDigits(season)}E${twoDigits(episode)}`).join(", ");

/** One line of episodes. A long list is cut, and shown in full as a tooltip. */
const Episodes = ({ text }: { text: string }) => (
  <div className="mt-1 line-clamp-2 max-w-64 text-xs text-muted-foreground" title={text}>
    {text}
  </div>
);

/** Searches again for what is missing, and for files that were removed. */
const AgainButton = ({ id, title, status, gone }: MediaRequest) => {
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

/** Whether seasons that come out later are added to the request of a show. */
const FutureOption = ({ id, future }: Pick<MediaRequest, "id" | "future">) => {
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

const FollowActions = ({ request }: { request: MediaRequest }) => {
  const { mediaType, title, status, gone, newSeasons } = request;
  return (
    <div className="mt-2 flex flex-wrap items-center gap-2">
      <AgainButton {...request} />
      {/* A film that is here can still be a bad copy. */}
      {mediaType === "movie" && status === "available" && !gone && <AnotherButton {...request} />}
      {newSeasons.length > 0 && (
        <SeasonDialog
          show={request}
          trigger={
            <Button
              size="sm"
              variant="outline"
              aria-label={t("Request a new season of {{title}}", { title })}
            >
              <Plus />
              {t("Request new season")}
            </Button>
          }
        />
      )}
      {mediaType === "tv" && <FutureOption {...request} />}
    </div>
  );
};

const Row = ({ request }: { request: MediaRequest }) => {
  const { id, title, mediaType, tmdbId, posterPath, seasons, status, statusMessage } = request;
  const { missing, removed, gone } = request;
  return (
    <TableRow>
      <TableCell>
        <div className="flex items-center gap-3">
          <Poster mediaType={mediaType} posterPath={posterPath} className="w-10" />
          <div className="min-w-0 whitespace-normal">
            <div className="flex items-center gap-1">
              <span className="font-medium">{title}</span>
              <TmdbActions mediaType={mediaType} tmdbId={tmdbId} title={title} />
            </div>
            <div className="text-xs text-muted-foreground">
              {joined([
                kindAndYear(request),
                seasons.length > 0 ? t("Seasons {{list}}", { list: seasons.join(", ") }) : "",
              ])}
            </div>
          </div>
        </div>
      </TableCell>
      <TableCell className="whitespace-normal">
        {gone && status === "available" ? (
          <StatusBadge tone="warn">{t("Files removed")}</StatusBadge>
        ) : (
          <RequestStatusBadge status={status} />
        )}
        {statusMessage !== "" && (
          <div className="mt-1 max-w-64 text-xs text-muted-foreground">{statusMessage}</div>
        )}
        {missing.length > 0 && <Episodes text={t("Missing: {{list}}", { list: codes(missing) })} />}
        {removed.length > 0 && <Episodes text={t("Removed: {{list}}", { list: codes(removed) })} />}
        <FollowActions request={request} />
      </TableCell>
      <TableCell>{request.requestedBy === "" ? "–" : request.requestedBy}</TableCell>
      <TableCell>{day(request.createdAt)}</TableCell>
      <TableCell className="text-end">
        <DecisionButtons id={id} title={title} status={status} />
        <DeleteButton id={id} title={title} />
      </TableCell>
    </TableRow>
  );
};

export const RequestTable = ({ requests }: { requests: MediaRequest[] }) => (
  <Table>
    <TableHeader>
      <TableRow>
        <TableHead>{t("Title")}</TableHead>
        <TableHead>{t("Status")}</TableHead>
        <TableHead>{t("Requested by")}</TableHead>
        <TableHead>{t("Date")}</TableHead>
        <TableHead>
          <span className="sr-only">{t("Delete")}</span>
        </TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      {requests.map((request) => (
        <Row key={request.id} request={request} />
      ))}
    </TableBody>
  </Table>
);
