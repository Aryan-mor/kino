import { ChevronRight } from "lucide-react";
import { useState } from "react";
import { EmptyNote, ErrorNote, Page, Section } from "@/components/page";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { useRequests } from "@/features/requests/queries";
import type { MediaRequest } from "@/features/requests/schema";
import { kindAndYear, Poster } from "@/features/requests/title";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { useLibraryTitles } from "./queries";
import { TitleFiles } from "./title-files";

const keyOf = (series: boolean, tmdbId: number) => `${series ? "tv" : "movie"}-${String(tmdbId)}`;

/** A title that opens to its files. They are only read once it is open. */
const RequestedTitle = ({ request }: { request: MediaRequest }) => {
  const { title, mediaType, tmdbId, posterPath } = request;
  return (
    <Collapsible className="rounded-lg border">
      <CollapsibleTrigger className="group flex w-full items-center gap-3 px-3 py-2 text-start">
        <ChevronRight className="size-4 shrink-0 transition-transform group-data-[state=open]:rotate-90 rtl:rotate-180" />
        <Poster mediaType={mediaType} posterPath={posterPath} className="w-10" />
        <span className="min-w-0">
          <span className="block text-sm font-medium">{title}</span>
          <span className="block text-xs text-muted-foreground">{kindAndYear(request)}</span>
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent className="border-t p-3">
        <TitleFiles mediaType={mediaType} tmdbId={tmdbId} />
      </CollapsibleContent>
    </Collapsible>
  );
};

/** The requests the library has at least one file of. */
const RequestedTitles = () => {
  const requests = useRequests();
  const library = useLibraryTitles();
  const [search, setSearch] = useState("");
  const error = requests.error ?? library.error;
  if (!requests.data || !library.data) {
    return error && <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  const held = new Set(library.data.items.map(({ series, tmdbId }) => keyOf(series, tmdbId)));
  const there = requests.data.items.filter(({ mediaType, tmdbId }) =>
    held.has(keyOf(mediaType === "tv", tmdbId)),
  );
  if (there.length === 0) {
    return <EmptyNote>{t("None of your requests is in the library yet.")}</EmptyNote>;
  }
  const wanted = search.trim().toLowerCase();
  const shown = there.filter(({ title }) => title.toLowerCase().includes(wanted));
  return (
    <Section>
      <Input
        type="search"
        aria-label={t("Find a title")}
        placeholder={t("Find a title")}
        value={search}
        onChange={(event) => {
          setSearch(event.target.value);
        }}
      />
      {shown.length === 0 && <EmptyNote>{t("Nothing found")}</EmptyNote>}
      <div className="space-y-2">
        {shown.map((request) => (
          <RequestedTitle key={request.id} request={request} />
        ))}
      </div>
    </Section>
  );
};

/** What was asked for and is here: look at the files, play one or delete it. */
export const ExplorePage = () => (
  <Page
    title={t("Explore")}
    text={t("Your requests that are in the library. Look at their files, play one or delete it.")}
  >
    <BuiltInOnly>{() => <RequestedTitles />}</BuiltInOnly>
  </Page>
);
