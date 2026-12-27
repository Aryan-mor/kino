import { Page } from "@/components/page";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { t } from "@/lib/i18n";
import { Discover } from "./discover";
import { RequestList } from "./request-list";
import { Trending } from "./trending";

/** What people asked for, from this app or from a player. */
export const RequestsPage = () => (
  <Page
    title={t("Requests")}
    text={t("Films and series people asked for, here or in Fladder and Streamyfin.")}
  >
    <BuiltInOnly>
      {({ tmdbConfigured }) => (
        <>
          <Discover tmdbConfigured={tmdbConfigured} />
          <RequestList />
          {tmdbConfigured && <Trending />}
        </>
      )}
    </BuiltInOnly>
  </Page>
);
