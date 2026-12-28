import { ChevronRight, Plus } from "lucide-react";
import { EmptyNote, ErrorNote } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { FutureOption } from "./future-option";
import { FileList } from "./library-files";
import { useLibraryFiles, useRequestOf, useSeasons } from "./queries";
import { RequestButton } from "./request-button";
import { RequestStatusBadge } from "./request-status";
import type { LibraryFile, MediaRequest, Season, TitleRef } from "./schema";
import { SeasonDialog } from "./season-dialog";

/** Whether asking for a season changes anything. */
const canAsk = ({ number, requested }: Season, request?: MediaRequest) =>
  !requested ||
  request?.status === "failed" ||
  request?.status === "declined" ||
  (request?.removed.some(({ season }) => season === number) ?? false);

interface SeasonStateProps {
  show: TitleRef;
  season: Season;
  request?: MediaRequest;
}

/** A season is here, can be asked for, or is on its way. */
const SeasonState = ({ show, season, request }: SeasonStateProps) => {
  if (season.have >= season.episodes) {
    return <StatusBadge tone="ok">{t("In the library")}</StatusBadge>;
  }
  if (canAsk(season, request)) {
    return <RequestButton item={show} season={season.number} />;
  }
  return request && request.status !== "available" ? (
    <RequestStatusBadge status={request.status} />
  ) : (
    <StatusBadge>{t("Requested")}</StatusBadge>
  );
};

interface SeasonRowProps {
  show: TitleRef;
  number: number;
  /** Missing for a season TMDB does not list, such as the specials. */
  season?: Season;
  files: LibraryFile[];
  request?: MediaRequest;
  open: boolean;
}

const SeasonRow = ({ show, number, season, files, request, open }: SeasonRowProps) => (
  <Collapsible defaultOpen={open} className="rounded-lg border">
    <div className="flex flex-wrap items-center gap-2 px-3 py-2">
      <CollapsibleTrigger className="group flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-start">
        <ChevronRight className="size-4 shrink-0 transition-transform group-data-[state=open]:rotate-90 rtl:rotate-180 rtl:group-data-[state=open]:rotate-90" />
        <span className="text-sm font-medium">
          {number === 0 ? t("Specials") : t("Season {{number}}", { number })}
        </span>
        <span className="text-xs text-muted-foreground">
          {season
            ? t("{{have}} of {{count}} episodes in the library", {
                have: season.have,
                count: season.episodes,
              })
            : t("Files: {{count}}", { count: files.length })}
        </span>
      </CollapsibleTrigger>
      {season && <SeasonState show={show} season={season} request={request} />}
    </div>
    <CollapsibleContent className="border-t p-3">
      {files.length > 0 ? (
        <FileList files={files} />
      ) : (
        <EmptyNote>{t("No episode of this season is in the library yet.")}</EmptyNote>
      )}
    </CollapsibleContent>
  </Collapsible>
);

/** The seasons of a show, each with its episodes that are here. */
export const ShowDetails = ({ show }: { show: TitleRef }) => {
  const seasons = useSeasons(show.tmdbId);
  const files = useLibraryFiles("tv", show.tmdbId);
  const request = useRequestOf(show);
  if (files.error && !files.data) {
    return <ErrorNote>{messageOf(files.error)}</ErrorNote>;
  }
  if (!files.data || (!seasons.data && !seasons.error)) {
    return <EmptyNote>{t("Loading")}</EmptyNote>;
  }
  const listed = seasons.data?.items ?? [];
  const held = files.data.items;
  // Without TMDB, and for specials, the files say which seasons there are.
  const numbers = [
    ...new Set([...listed.map(({ number }) => number), ...held.map(({ season }) => season)]),
  ].toSorted((a, b) => a - b);
  return (
    <div className="space-y-3">
      {files.error && <ErrorNote>{messageOf(files.error)}</ErrorNote>}
      {seasons.error && <ErrorNote>{messageOf(seasons.error)}</ErrorNote>}
      {seasons.data && (
        <div className="flex flex-wrap items-center gap-3">
          <SeasonDialog
            show={show}
            trigger={
              <Button size="sm" variant="outline">
                <Plus />
                {t("Choose seasons")}
              </Button>
            }
          />
          {request && <FutureOption {...request} />}
        </div>
      )}
      {numbers.length === 0 && !seasons.error && (
        <EmptyNote>{t("TMDB lists no seasons yet.")}</EmptyNote>
      )}
      <div className="space-y-2">
        {numbers.map((number) => (
          <SeasonRow
            key={number}
            show={show}
            number={number}
            season={listed.find((season) => season.number === number)}
            files={held.filter(({ season }) => season === number)}
            request={request}
            open={numbers.length === 1}
          />
        ))}
      </div>
    </div>
  );
};
