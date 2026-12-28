import { Check, Plus, Trash2, X } from "lucide-react";
import { toast } from "sonner";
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
import { AgainButton } from "./again-button";
import { AnotherButton } from "./another-button";
import { FutureOption } from "./future-option";
import { useRefreshRequests } from "./queries";
import { RequestStatusBadge } from "./request-status";
import type { Episode, MediaRequest } from "./schema";
import { SeasonDialog } from "./season-dialog";
import { episodeCode, kindAndYear, Poster, TmdbActions } from "./title";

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

const codes = (episodes: Episode[]) => episodes.map(episodeCode).join(", ");

/** One line of episodes. A long list is cut, and shown in full as a tooltip. */
const Episodes = ({ text }: { text: string }) => (
  <div className="mt-1 line-clamp-2 max-w-64 text-xs text-muted-foreground" title={text}>
    {text}
  </div>
);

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

const Row = ({ request, onOpen }: { request: MediaRequest; onOpen: () => void }) => {
  const { id, title, mediaType, tmdbId, posterPath, seasons, status, statusMessage } = request;
  const { missing, removed, gone } = request;
  return (
    <TableRow>
      <TableCell>
        <div className="flex items-center gap-3">
          <Poster mediaType={mediaType} posterPath={posterPath} className="w-10" />
          <div className="min-w-0 whitespace-normal">
            <div className="flex items-center gap-1">
              <button
                type="button"
                className="cursor-pointer text-start font-medium hover:underline"
                onClick={onOpen}
              >
                {title}
              </button>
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

interface RequestTableProps {
  requests: MediaRequest[];
  /** Opens the files or seasons of a title. */
  onOpen: (request: MediaRequest) => void;
}

export const RequestTable = ({ requests, onOpen }: RequestTableProps) => (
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
        <Row
          key={request.id}
          request={request}
          onOpen={() => {
            onOpen(request);
          }}
        />
      ))}
    </TableBody>
  </Table>
);
