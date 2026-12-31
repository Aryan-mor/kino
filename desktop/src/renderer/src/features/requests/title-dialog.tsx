import { ErrorNote } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { FavoriteButton } from "./favorite-button";
import { MovieDetails } from "./movie-details";
import { useRequestOf, useRequests } from "./queries";
import { RequestStatusBadge } from "./request-status";
import type { TitleRef } from "./schema";
import { ShowDetails } from "./show-details";
import { kindAndYear, Poster, TmdbActions } from "./title";

const State = ({ title }: { title: TitleRef }) => {
  const request = useRequestOf(title);
  if (!request) {
    return null;
  }
  return request.gone && request.status === "available" ? (
    <StatusBadge tone="warn">{t("Files removed")}</StatusBadge>
  ) : (
    <RequestStatusBadge status={request.status} />
  );
};

/** The list behind the dialog cannot be seen or read while it is open. */
const RequestsError = () => {
  const { error } = useRequests();
  return error && <ErrorNote>{messageOf(error)}</ErrorNote>;
};

const Heading = ({ title }: { title: TitleRef }) => {
  const { mediaType, tmdbId, posterPath, overview = "" } = title;
  return (
    <div className="flex items-start gap-4">
      <Poster mediaType={mediaType} posterPath={posterPath} className="w-24" />
      <DialogHeader className="min-w-0 flex-1 items-start gap-1 text-start">
        <DialogTitle className="pe-6 leading-snug">
          <bdi>{title.title}</bdi>
        </DialogTitle>
        <DialogDescription>{kindAndYear(title)}</DialogDescription>
        <div className="flex flex-wrap items-center gap-2">
          <State title={title} />
          <FavoriteButton {...title} />
          <TmdbActions mediaType={mediaType} tmdbId={tmdbId} title={title.title} />
        </div>
        {overview !== "" && (
          <p className="line-clamp-4 text-xs text-muted-foreground" dir="auto">
            {overview}
          </p>
        )}
      </DialogHeader>
    </div>
  );
};

interface TitleDialogProps {
  title: TitleRef;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** Everything about one title: its files or seasons, to play, ask for or delete. */
export const TitleDialog = ({ title, open, onOpenChange }: TitleDialogProps) => (
  <Dialog open={open} onOpenChange={onOpenChange}>
    <DialogContent className="max-h-[85vh] grid-cols-[minmax(0,1fr)] content-start overflow-y-auto sm:max-w-3xl">
      <Heading title={title} />
      <RequestsError />
      {title.mediaType === "movie" ? <MovieDetails movie={title} /> : <ShowDetails show={title} />}
    </DialogContent>
  </Dialog>
);
