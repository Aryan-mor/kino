import { EmptyNote, ErrorNote } from "@/components/page";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { AgainButton } from "./again-button";
import { AnotherButton } from "./another-button";
import { FilesDialog } from "./files-dialog";
import { FileList } from "./library-files";
import { useLibraryFiles, useRequestOf } from "./queries";
import { RequestButton } from "./request-button";
import type { MediaRequest, TitleRef } from "./schema";

/** What can be done for a film the library does not have. */
const Missing = ({ movie, request }: { movie: TitleRef; request?: MediaRequest }) => {
  if (!request || request.status === "declined") {
    return <RequestButton item={movie} />;
  }
  if (request.status === "failed" || request.gone) {
    return <AgainButton {...request} />;
  }
  // One that waits for approval is not searched yet. The badge above says so.
  return request.status === "pending" || request.status === "searching" ? (
    <EmptyNote>{t("Kino is looking for it. It shows up here when it is found.")}</EmptyNote>
  ) : null;
};

/** The files of a film, and the ways to get one or one more. */
export const MovieDetails = ({ movie }: { movie: TitleRef }) => {
  const { data, error } = useLibraryFiles("movie", movie.tmdbId);
  const request = useRequestOf(movie);
  if (!data) {
    return error ? (
      <ErrorNote>{messageOf(error)}</ErrorNote>
    ) : (
      <EmptyNote>{t("Loading")}</EmptyNote>
    );
  }
  const searching = request?.status === "pending" || request?.status === "searching";
  return (
    <div className="space-y-3">
      {error && <ErrorNote>{messageOf(error)}</ErrorNote>}
      {data.items.length === 0 ? (
        <Missing movie={movie} request={request} />
      ) : (
        <>
          <div className="flex flex-wrap gap-2">
            {!searching && <AnotherButton {...movie} />}
            <FilesDialog movie={movie} />
          </div>
          <FileList files={data.items} />
        </>
      )}
    </div>
  );
};
