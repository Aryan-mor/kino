import { Files, ListVideo, Play, Plus } from "lucide-react";
import { useState } from "react";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { openInPlayer } from "./library-files";
import { readLibraryFiles } from "./queries";
import { RequestButton } from "./request-button";
import { RequestStatusBadge } from "./request-status";
import type { Discovered } from "./schema";
import { kindAndYear, Poster } from "./title";
import { TitleDialog } from "./title-dialog";

/** A film that failed or was declined can be asked for again. */
const canRequest = ({ inLibrary, requestStatus }: Discovered) =>
  requestStatus === "failed" ||
  requestStatus === "declined" ||
  (requestStatus === undefined && !inLibrary);

const Availability = ({ inLibrary, partial, requestStatus }: Discovered) => {
  if (requestStatus !== undefined) {
    return <RequestStatusBadge status={requestStatus} />;
  }
  if (!inLibrary) {
    return null;
  }
  return partial ? (
    <StatusBadge tone="warn">{t("Partly in the library")}</StatusBadge>
  ) : (
    <StatusBadge tone="ok">{t("In the library")}</StatusBadge>
  );
};

/** Plays the only file of a film. With more than one, the person picks. */
const PlayButton = ({ item, onChoose }: { item: Discovered; onChoose: () => void }) => {
  const { busy, start } = useAction<"play">();
  const play = async () => {
    const { items } = await readLibraryFiles(item.mediaType, item.tmdbId);
    const [first] = items;
    if (first && items.length === 1) {
      await openInPlayer(first.id);
    } else {
      onChoose();
    }
  };
  return (
    <Button
      size="sm"
      className="flex-1"
      aria-label={t("Play {{name}}", { name: item.title })}
      loading={busy !== null}
      onClick={() => {
        start("play", play);
      }}
    >
      {busy === null && <Play />}
      {t("Play")}
    </Button>
  );
};

/** A show opens to its seasons, where each can be played or asked for. */
const ShowButton = ({ item, onOpen }: { item: Discovered; onOpen: () => void }) => {
  const { title, inLibrary, requestStatus, newSeason } = item;
  const open = (asks: boolean, text: string, label: string) => (
    <Button
      size="sm"
      variant={asks ? "default" : "secondary"}
      className="w-full"
      aria-label={label}
      onClick={onOpen}
    >
      {asks ? <Plus /> : <ListVideo />}
      {text}
    </Button>
  );
  if (newSeason) {
    return open(true, t("Request new season"), t("Request a new season of {{title}}", { title }));
  }
  if (!inLibrary && requestStatus === undefined) {
    return open(true, t("Request"), t("Request {{title}}", { title }));
  }
  return open(false, t("Seasons"), t("Seasons of {{title}}", { title }));
};

/** A film that is here is played at once. Its files and the search for more are one click away. */
const HeldMovieButtons = ({ item, onOpen }: { item: Discovered; onOpen: () => void }) => {
  const label = t("Files of {{title}}", { title: item.title });
  return (
    <div className="flex gap-2">
      <PlayButton item={item} onChoose={onOpen} />
      <Button size="sm" variant="secondary" aria-label={label} title={label} onClick={onOpen}>
        <Files />
      </Button>
    </div>
  );
};

const CardButton = ({ item, onOpen }: { item: Discovered; onOpen: () => void }) => {
  if (item.mediaType === "tv") {
    return <ShowButton item={item} onOpen={onOpen} />;
  }
  if (item.inLibrary) {
    return <HeldMovieButtons item={item} onOpen={onOpen} />;
  }
  return canRequest(item) ? <RequestButton item={item} className="w-full" /> : null;
};

const TitleCard = ({ item }: { item: Discovered }) => {
  const [open, setOpen] = useState(false);
  const show = () => {
    setOpen(true);
  };
  return (
    <li className="flex min-w-0 flex-col gap-2 rounded-lg border bg-background p-2">
      {/* The title under it does the same, so the keyboard passes this one by. */}
      <button type="button" tabIndex={-1} aria-hidden className="cursor-pointer" onClick={show}>
        <Poster
          mediaType={item.mediaType}
          posterPath={item.posterPath}
          large
          className="w-full [&_svg]:size-8"
        />
      </button>
      <div className="flex min-w-0 flex-col items-start gap-1">
        <h3 className="w-full min-w-0 text-sm font-semibold">
          <button
            type="button"
            className="line-clamp-2 w-full cursor-pointer text-start hover:underline"
            title={item.title}
            onClick={show}
          >
            <bdi>{item.title}</bdi>
          </button>
        </h3>
        <p className="text-xs text-muted-foreground">{kindAndYear(item)}</p>
        <Availability {...item} />
      </div>
      <div className="mt-auto">
        <CardButton item={item} onOpen={show} />
      </div>
      <TitleDialog title={item} open={open} onOpenChange={setOpen} />
    </li>
  );
};

interface TitleGridProps {
  items: Discovered[];
  busy?: boolean;
  /** One line that scrolls sideways, for a short preview. */
  oneRow?: boolean;
}

/** Titles as posters. Each opens to what can be done with it. */
export const TitleGrid = ({ items, busy, oneRow }: TitleGridProps) => (
  <ul
    className={cn(
      "grid gap-3",
      oneRow
        ? "auto-cols-[10rem] grid-flow-col overflow-x-auto pb-2"
        : "grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))]",
    )}
    aria-busy={busy}
  >
    {items.map((item) => (
      <TitleCard key={`${item.mediaType}:${item.tmdbId}`} item={item} />
    ))}
  </ul>
);
