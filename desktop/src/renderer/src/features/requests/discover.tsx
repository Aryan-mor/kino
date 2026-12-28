import { Plus } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Notice } from "@/components/notice";
import { EmptyNote, ErrorNote, Section } from "@/components/page";
import { Pages } from "@/components/pages";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { messageOf, useAction } from "@/hooks/use-action";
import { useSettled } from "@/hooks/use-settled";
import { t } from "@/lib/i18n";
import { create } from "@/lib/service";
import { AnotherButton } from "./another-button";
import { FilesDialog } from "./files-dialog";
import { useDiscover, useRefreshRequests, type Search } from "./queries";
import { RequestStatusBadge } from "./request-status";
import type { Discovered } from "./schema";
import { SeasonDialog } from "./season-dialog";
import { kindAndYear, Poster, TmdbActions } from "./title";

const TYPES = ["all", "movie", "tv"] as const;

const isType = (value: string): value is Search["type"] => TYPES.some((type) => type === value);

/**
 * A title that failed or was declined can be asked for again, a show that lacks episodes can be
 * completed, and a requested show can get another season.
 */
const canRequest = ({ inLibrary, partial, requestStatus, newSeason }: Discovered) =>
  newSeason ||
  requestStatus === "failed" ||
  requestStatus === "declined" ||
  (requestStatus === undefined && (!inLibrary || partial));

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

const RequestButton = ({ item, disabled }: { item: Discovered; disabled?: boolean }) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"request">();
  const { mediaType, tmdbId, title, year, posterPath } = item;
  const request = async () => {
    await create("/panel/requests", { mediaType, tmdbId, title, year, posterPath });
    toast(t("Requested {{title}}", { title }));
    await refresh();
  };
  return (
    <Button
      size="sm"
      aria-label={t("Request {{title}}", { title })}
      loading={busy !== null}
      disabled={disabled}
      onClick={() => {
        start("request", request);
      }}
    >
      {busy === null && <Plus />}
      {t("Request")}
    </Button>
  );
};

const RequestShowButton = ({ item }: { item: Discovered }) => (
  <SeasonDialog
    show={item}
    trigger={
      <Button size="sm" aria-label={t("Request {{title}}", { title: item.title })}>
        <Plus />
        {item.newSeason ? t("Request new season") : t("Request")}
      </Button>
    }
  />
);

/** A film that is here can be searched anew, or one of the files Telegram has now picked. */
const OwnedMovieButtons = ({ item }: { item: Discovered }) => {
  const searching = item.requestStatus === "pending" || item.requestStatus === "searching";
  return (
    <>
      {!searching && <AnotherButton {...item} />}
      <FilesDialog movie={item} />
    </>
  );
};

/**
 * The button that fits a title. A film in the library offers a new file, and otherwise it is off
 * when there is nothing to ask for.
 */
const AskButton = ({ item }: { item: Discovered }) => {
  if (item.mediaType === "movie" && item.inLibrary) {
    return <OwnedMovieButtons item={item} />;
  }
  if (!canRequest(item)) {
    return <RequestButton item={item} disabled />;
  }
  return item.mediaType === "tv" ? (
    <RequestShowButton item={item} />
  ) : (
    <RequestButton item={item} />
  );
};

const Result = ({ item }: { item: Discovered }) => (
  <li className="flex gap-3 rounded-lg border bg-background p-3">
    <Poster mediaType={item.mediaType} posterPath={item.posterPath} className="w-16 self-start" />
    <div className="flex min-w-0 flex-1 flex-col items-start gap-1">
      <div className="flex w-full min-w-0 items-center gap-1">
        <h3 className="min-w-0 truncate text-sm font-semibold" title={item.title}>
          {item.title}
        </h3>
        <TmdbActions mediaType={item.mediaType} tmdbId={item.tmdbId} title={item.title} />
      </div>
      <p className="text-xs text-muted-foreground">{kindAndYear(item)}</p>
      <p className="line-clamp-2 text-xs text-muted-foreground">{item.overview}</p>
      <div className="mt-auto flex flex-wrap items-center gap-2 pt-1 pb-0.5">
        <Availability {...item} />
        <AskButton item={item} />
      </div>
    </div>
  </li>
);

/** Titles as cards, each with its button to ask for it. */
export const TitleGrid = ({ items, busy }: { items: Discovered[]; busy?: boolean }) => (
  <ul className="grid gap-3 md:grid-cols-2" aria-busy={busy}>
    {items.map((item) => (
      <Result key={`${item.mediaType}:${item.tmdbId}`} item={item} />
    ))}
  </ul>
);

const Results = ({ search, onPage }: { search: Search; onPage: (page: number) => void }) => {
  const { data, error, isPlaceholderData } = useDiscover(search);
  if (search.query === "") {
    return null;
  }
  if (error) {
    return <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  if (!data) {
    return <EmptyNote>{t("Loading")}</EmptyNote>;
  }
  return (
    <>
      {data.items.length === 0 ? (
        <EmptyNote>{t("Nothing found")}</EmptyNote>
      ) : (
        <TitleGrid items={data.items} busy={isPlaceholderData} />
      )}
      {data.pages > 1 && (
        <Pages page={search.page} pages={data.pages} disabled={isPlaceholderData} onPage={onPage} />
      )}
    </>
  );
};

const SearchForm = () => {
  const [typed, setTyped] = useState("");
  const [type, setType] = useState<Search["type"]>("all");
  const query = useSettled(typed.trim());
  // Another search starts at its first page again.
  const [turned, setTurned] = useState({ query, type, page: 1 });
  const page = turned.query === query && turned.type === type ? turned.page : 1;
  const names = { all: t("All"), movie: t("Movies"), tv: t("Shows") };
  return (
    <Tabs
      className="gap-4"
      value={type}
      onValueChange={(next) => {
        if (isType(next)) {
          setType(next);
        }
      }}
    >
      <div className="flex flex-wrap gap-2">
        <Input
          type="search"
          className="min-w-48 flex-1"
          aria-label={t("Search for a film or series")}
          placeholder={t("Search for a film or series")}
          value={typed}
          onChange={(event) => {
            setTyped(event.target.value);
          }}
        />
        <TabsList>
          {TYPES.map((option) => (
            <TabsTrigger key={option} value={option}>
              {names[option]}
            </TabsTrigger>
          ))}
        </TabsList>
      </div>
      <TabsContent value={type} className="space-y-4 empty:hidden">
        <Results
          search={{ query, type, page }}
          onPage={(next) => {
            setTurned({ query, type, page: next });
          }}
        />
      </TabsContent>
    </Tabs>
  );
};

/** Finds a title and asks for it. */
export const Discover = ({ tmdbConfigured }: { tmdbConfigured: boolean }) => (
  <Section
    title={t("Discover and request")}
    text={t("Kino searches Telegram for a requested title and adds it to your library.")}
  >
    {tmdbConfigured ? (
      <SearchForm />
    ) : (
      <Notice tone="warn">
        {t(
          "Searching for titles needs a TMDB key. Add TMDB_API_KEY to the settings file of the service, then restart it.",
        )}
      </Notice>
    )}
  </Section>
);
