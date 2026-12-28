import { Page } from "@/components/page";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { t } from "@/lib/i18n";
import { Discover } from "./discover";
import { RequestList } from "./request-list";
import { Trending } from "./trending";

/** Finds any title, to watch it or ask for it, and lists what people asked for. */
export const RequestsPage = () => (
  <Page
    title={t("Explore")}
    text={t("Search for a film or series, watch what you have and ask for what you lack.")}
  >
    <BuiltInOnly>
      {({ tmdbConfigured }) => (
        <Discover tmdbConfigured={tmdbConfigured}>
          <RequestList />
          {tmdbConfigured && <Trending />}
        </Discover>
      )}
    </BuiltInOnly>
  </Page>
);
