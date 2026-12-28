import { Check, Copy, ExternalLink, Film, Tv } from "lucide-react";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { messageOf } from "@/hooks/use-action";
import { joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import type { Episode, MediaType } from "./schema";

const POSTERS = "https://image.tmdb.org/t/p/";

interface TitleProps {
  mediaType: MediaType;
  year: number;
}

/** "Movie · 2010". */
export const kindAndYear = ({ mediaType, year }: TitleProps) =>
  joined([mediaType === "movie" ? t("Movie") : t("Show"), year === 0 ? "" : String(year)]);

const twoDigits = (value: number) => String(value).padStart(2, "0");

/** "S01E02". */
export const episodeCode = ({ season, episode }: Episode) =>
  `S${twoDigits(season)}E${twoDigits(episode)}`;

interface PosterProps {
  mediaType: MediaType;
  posterPath: string;
  /** For a poster shown wide, which needs more pixels. */
  large?: boolean;
  className?: string;
}

/** The poster of a title, or an icon when it has none. The title stands beside it. */
export const Poster = ({ mediaType, posterPath, large, className }: PosterProps) => {
  const Icon = mediaType === "movie" ? Film : Tv;
  return (
    <div
      className={cn(
        "flex aspect-2/3 shrink-0 items-center justify-center overflow-hidden rounded-md border bg-muted text-muted-foreground",
        className,
      )}
    >
      {posterPath === "" ? (
        <Icon className="size-4" />
      ) : (
        <img
          src={`${POSTERS}${large ? "w342" : "w154"}${posterPath}`}
          alt=""
          loading="lazy"
          className="size-full object-cover"
        />
      )}
    </div>
  );
};

const TMDB = "https://www.themoviedb.org";

interface TmdbActionsProps {
  mediaType: MediaType;
  tmdbId: number;
  title: string;
}

/** Opens a title on TMDB, or copies its TMDB ID. */
export const TmdbActions = ({ mediaType, tmdbId, title }: TmdbActionsProps) => {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) {
      return undefined;
    }
    const timer = setTimeout(() => {
      setCopied(false);
    }, 2000);
    return () => {
      clearTimeout(timer);
    };
  }, [copied]);
  if (tmdbId <= 0) {
    return null;
  }
  const url = `${TMDB}/${mediaType === "tv" ? "tv" : "movie"}/${String(tmdbId)}`;
  const openLabel = t("Open {{title}} on TMDB", { title });
  const copyLabel = t("Copy the TMDB ID of {{title}}", { title });
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(String(tmdbId));
      setCopied(true);
      toast(t("TMDB ID copied"));
    } catch (error) {
      toast.error(messageOf(error));
    }
  };
  return (
    <span className="inline-flex shrink-0 items-center text-muted-foreground">
      <Button
        size="icon"
        variant="ghost"
        className="size-6 [&_svg]:size-3.5"
        aria-label={openLabel}
        title={openLabel}
        onClick={() => {
          window.desktop.openLink(url).catch((error: unknown) => {
            toast.error(messageOf(error));
          });
        }}
      >
        <ExternalLink />
      </Button>
      <Button
        size="icon"
        variant="ghost"
        className="size-6 [&_svg]:size-3.5"
        aria-label={copyLabel}
        title={copyLabel}
        onClick={() => {
          void copy();
        }}
      >
        {copied ? <Check className="text-emerald-600" /> : <Copy />}
      </Button>
    </span>
  );
};
