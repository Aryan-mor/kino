import { EmptyNote, ErrorNote } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { FileRow } from "./library-files";
import { useMissingEpisodes } from "./queries";
import type { LibraryFile, MissingEpisode, Season } from "./schema";
import { episodeCode } from "./title";

/** An episode that is not here, with a mark where its Play button would be. */
const MissingRow = ({ season, episode }: { season: number; episode: MissingEpisode }) => (
  <li className="flex flex-wrap items-center gap-3 rounded-lg border border-dashed p-3">
    <p className="min-w-0 flex-1 basis-64 text-sm text-muted-foreground" dir="auto">
      <span className="me-2 tabular-nums">{episodeCode({ season, episode: episode.number })}</span>
      {episode.name}
    </p>
    {episode.aired ? (
      <StatusBadge tone="warn">{t("Missing")}</StatusBadge>
    ) : (
      <StatusBadge>{t("Not aired yet")}</StatusBadge>
    )}
  </li>
);

interface SeasonEpisodesProps {
  tmdbId: number;
  number: number;
  /** Missing for a season TMDB does not list, such as the specials. */
  season?: Season;
  files: LibraryFile[];
}

/** The episodes of a season in order: those that are here to play, and those that are not. */
export const SeasonEpisodes = ({ tmdbId, number, season, files }: SeasonEpisodesProps) => {
  // TMDB may have more specials than are here, and no count of them comes with the seasons.
  const lacking = season ? season.have < season.episodes : number === 0;
  const { data, error, isLoading } = useMissingEpisodes(tmdbId, number, lacking);
  // The files are read on their own, so one may have just arrived.
  // An answer from before the season was complete stays in the cache.
  const missing = ((lacking ? data?.items : undefined) ?? []).filter(
    (item) => !files.some(({ episode }) => episode === item.number),
  );
  const rows = [
    ...files.map((file) => ({ at: file.episode, row: <FileRow key={file.id} file={file} /> })),
    ...missing.map((item) => ({
      at: item.number,
      row: <MissingRow key={`missing-${item.number}`} season={number} episode={item} />,
    })),
  ].toSorted((a, b) => a.at - b.at);
  return (
    <div className="space-y-2">
      {/* TMDB need not list specials at all, so their files are shown without a complaint. */}
      {error && season && <ErrorNote>{messageOf(error)}</ErrorNote>}
      {rows.length > 0 && <ul className="space-y-2">{rows.map(({ row }) => row)}</ul>}
      {rows.length === 0 && (
        <EmptyNote>
          {isLoading ? t("Loading") : t("No episode of this season is in the library yet.")}
        </EmptyNote>
      )}
    </div>
  );
};
