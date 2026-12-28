import { Search as SearchIcon } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Notice } from "@/components/notice";
import { EmptyNote, ErrorNote } from "@/components/page";
import { Pages } from "@/components/pages";
import { Input } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { messageOf } from "@/hooks/use-action";
import { useSettled } from "@/hooks/use-settled";
import { t } from "@/lib/i18n";
import { useDiscover, type Search } from "./queries";
import { TitleGrid } from "./title-card";

const TYPES = ["all", "movie", "tv"] as const;

const isType = (value: string): value is Search["type"] => TYPES.some((type) => type === value);

const Results = ({ search, onPage }: { search: Search; onPage: (page: number) => void }) => {
  const { data, error, isPlaceholderData } = useDiscover(search);
  if (search.query === "") {
    return null;
  }
  // A read that fails later keeps what is shown, and the dialog that is open over it.
  if (!data) {
    return error ? (
      <ErrorNote>{messageOf(error)}</ErrorNote>
    ) : (
      <EmptyNote>{t("Loading")}</EmptyNote>
    );
  }
  return (
    <>
      {error && <ErrorNote>{messageOf(error)}</ErrorNote>}
      {data.items.length === 0 ? (
        <EmptyNote>{t("Nothing found")}</EmptyNote>
      ) : (
        // What can be watched now comes first.
        <TitleGrid
          items={data.items.toSorted((a, b) => Number(b.inLibrary) - Number(a.inLibrary))}
          busy={isPlaceholderData}
        />
      )}
      {data.pages > 1 && (
        <Pages page={search.page} pages={data.pages} disabled={isPlaceholderData} onPage={onPage} />
      )}
    </>
  );
};

/** The search box. Its results take the place of the page under it. */
const SearchForm = ({ children }: { children: ReactNode }) => {
  const [typed, setTyped] = useState("");
  const [type, setType] = useState<Search["type"]>("all");
  const query = useSettled(typed.trim());
  // Another search starts at its first page again.
  const [turned, setTurned] = useState({ query, type, page: 1 });
  const page = turned.query === query && turned.type === type ? turned.page : 1;
  const names = { all: t("All"), movie: t("Movies"), tv: t("Shows") };
  return (
    <>
      <Tabs
        className="gap-4"
        value={type}
        onValueChange={(next) => {
          if (isType(next)) {
            setType(next);
          }
        }}
      >
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative min-w-48 flex-1">
            <SearchIcon className="pointer-events-none absolute inset-s-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              type="search"
              className="h-11 ps-9"
              aria-label={t("Search for a film or series")}
              placeholder={t("Search for a film or series")}
              value={typed}
              onChange={(event) => {
                setTyped(event.target.value);
              }}
            />
          </div>
          {query !== "" && (
            <TabsList>
              {TYPES.map((option) => (
                <TabsTrigger key={option} value={option}>
                  {names[option]}
                </TabsTrigger>
              ))}
            </TabsList>
          )}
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
      {query === "" && children}
    </>
  );
};

/** Finds a title. Without a search it shows `children`. */
export const Discover = ({
  tmdbConfigured,
  children,
}: {
  tmdbConfigured: boolean;
  children: ReactNode;
}) =>
  tmdbConfigured ? (
    <SearchForm>{children}</SearchForm>
  ) : (
    <>
      <Notice tone="warn">
        {t(
          "Searching for titles needs a TMDB key. Add TMDB_API_KEY to the settings file of the service, then restart it.",
        )}
      </Notice>
      {children}
    </>
  );
