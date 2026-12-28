import { Link } from "react-router";
import { EmptyNote, ErrorNote, Section } from "@/components/page";
import { Pages } from "@/components/pages";
import { Button } from "@/components/ui/button";
import { messageOf } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { useTrending } from "./queries";
import type { MediaType } from "./schema";
import { TitleGrid } from "./title-card";

const SHOWN = 6;

export const trendingTitle = (type: MediaType) =>
  type === "movie" ? t("Trending films") : t("Trending series");

interface TrendingListProps {
  type: MediaType;
  page?: number;
  /** How many of the page to show. All of it when not given. */
  limit?: number;
  onPage?: (page: number) => void;
}

/** One page of what is popular today. */
export const TrendingList = ({ type, page = 1, limit, onPage }: TrendingListProps) => {
  const { data, error, isPlaceholderData, refetch } = useTrending(type, page);
  // A read that fails later keeps what is already shown.
  if (!data) {
    if (!error) {
      return <EmptyNote>{t("Loading")}</EmptyNote>;
    }
    return (
      <>
        <ErrorNote>{messageOf(error)}</ErrorNote>
        <Button size="sm" variant="outline" onClick={() => void refetch()}>
          {t("Try again")}
        </Button>
      </>
    );
  }
  if (data.items.length === 0) {
    return <EmptyNote>{t("Nothing found")}</EmptyNote>;
  }
  return (
    <>
      <TitleGrid
        items={data.items.slice(0, limit)}
        busy={isPlaceholderData}
        oneRow={limit !== undefined}
      />
      {onPage && data.pages > 1 && (
        <Pages page={page} pages={data.pages} disabled={isPlaceholderData} onPage={onPage} />
      )}
    </>
  );
};

const TrendingSection = ({ type }: { type: MediaType }) => {
  const title = trendingTitle(type);
  return (
    <Section
      title={title}
      actions={
        <Button asChild size="sm" variant="outline">
          <Link to={`/requests/trending/${type}`} aria-label={t("See more: {{title}}", { title })}>
            {t("See more")}
          </Link>
        </Button>
      }
    >
      <TrendingList type={type} limit={SHOWN} />
    </Section>
  );
};

/** The first of what is popular today, films first. */
export const Trending = () => (
  <>
    <TrendingSection type="movie" />
    <TrendingSection type="tv" />
  </>
);
