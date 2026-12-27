import { ArrowLeft } from "lucide-react";
import { useState } from "react";
import { Link, Navigate, useParams } from "react-router";
import { Page, Section } from "@/components/page";
import { Button } from "@/components/ui/button";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { t } from "@/lib/i18n";
import type { MediaType } from "./schema";
import { TrendingList, trendingTitle } from "./trending";

const PagedList = ({ type }: { type: MediaType }) => {
  const [page, setPage] = useState(1);
  return <TrendingList type={type} page={page} onPage={setPage} />;
};

/** Everything that is popular today of one kind, page by page. */
export const TrendingPage = () => {
  const { type } = useParams();
  if (type !== "movie" && type !== "tv") {
    return <Navigate to="/requests" replace />;
  }
  return (
    <Page title={trendingTitle(type)}>
      <Button asChild size="sm" variant="outline">
        <Link to="/requests">
          <ArrowLeft />
          {t("Requests")}
        </Link>
      </Button>
      <BuiltInOnly>
        {() => (
          <Section>
            <PagedList key={type} type={type} />
          </Section>
        )}
      </BuiltInOnly>
    </Page>
  );
};
