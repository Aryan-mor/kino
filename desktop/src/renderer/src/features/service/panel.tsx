import { Fragment, useEffect } from "react";
import { HashRouter, Navigate, Route, Routes } from "react-router";
import { Shell } from "@/components/layout/shell";
import { TabbedScreens } from "@/components/layout/tabbed-screens";
import { ErrorNote } from "@/components/page";
import { WaitingScreen } from "@/components/waiting-screen";
import { WindowFrame } from "@/components/window-frame";
import { AccountsPage } from "@/features/accounts/accounts-page";
import { AutoFilterPage } from "@/features/auto-filter/auto-filter-page";
import { AwayPage } from "@/features/away/away-page";
import { BackupPage } from "@/features/backup/backup-page";
import { BotsPage } from "@/features/bots/bots-page";
import { CachePage } from "@/features/cache/cache-page";
import { ChannelPage } from "@/features/channel/channel-page";
import { ConnectionPage } from "@/features/connection/connection-page";
import { ExplorePage } from "@/features/explore/explore-page";
import { HomeVideosPage } from "@/features/home-videos/home-videos-page";
import { LibraryFoldersPage } from "@/features/library-folders/library-folders-page";
import { LocalFilesPage } from "@/features/local-files/local-files-page";
import { LogDetailsPage } from "@/features/logs/log-details-page";
import { LogsPage } from "@/features/logs/logs-page";
import { MirrorsPage } from "@/features/mirrors/mirrors-page";
import { OverviewPage } from "@/features/overview/overview-page";
import { RequestsPage } from "@/features/requests/requests-page";
import { TrendingPage } from "@/features/requests/trending-page";
import { RulesPage } from "@/features/rules/rules-page";
import { settingsScreens } from "@/features/settings/screens";
import { SharedLibraryPage } from "@/features/shared-library/shared-library-page";
import { sourceScreens } from "@/features/sources/screens";
import { SourcesPage } from "@/features/sources/sources-page";
import { SubtitlesPage } from "@/features/subtitles/subtitles-page";
import { TelegramApiPage } from "@/features/telegram-api/telegram-api-page";
import { UploadPacePage } from "@/features/upload-pace/upload-pace-page";
import { UsersPage } from "@/features/users/users-page";
import { messageOf } from "@/hooks/use-action";
import { hasChosenLanguage, isUiLanguage, setUiLanguage, t, useUiLanguage } from "@/lib/i18n";
import { ServiceOfflineError } from "@/lib/service";
import { useServiceState } from "./queries";
import { useRestarting } from "./restart";

/** Everything the app shows for a service that is set up. */
export const Panel = ({ serviceVersion }: { serviceVersion: string }) => {
  const { data: state, error } = useServiceState();
  const restarting = useRestarting();
  const language = useUiLanguage();
  const savedLanguage = state?.uiLanguage;

  useEffect(() => {
    if (isUiLanguage(savedLanguage) && !hasChosenLanguage()) {
      setUiLanguage(savedLanguage);
    }
  }, [savedLanguage]);

  // While it starts, the service answers with an empty state. The screens would say that no account
  // is signed in, so they wait for a full one.
  if (restarting || error instanceof ServiceOfflineError || (!state && !error) || state?.starting) {
    return <WaitingScreen text={t("The server is getting ready.")} />;
  }
  if (!state) {
    return (
      <WindowFrame>
        <main className="flex min-h-full items-center justify-center p-6">
          <ErrorNote>{messageOf(error)}</ErrorNote>
        </main>
      </WindowFrame>
    );
  }
  return (
    // A new language redraws every text, also in parts that did not change otherwise.
    <Fragment key={language}>
      <HashRouter>
        <Routes>
          <Route element={<Shell state={state} serviceVersion={serviceVersion} />}>
            <Route index element={<OverviewPage />} />
            <Route path="requests" element={<RequestsPage />} />
            <Route path="requests/trending/:type" element={<TrendingPage />} />
            <Route path="explore" element={<ExplorePage />} />
            <Route path="channel" element={<ChannelPage />} />
            <Route path="mirrors" element={<MirrorsPage />} />
            <Route path="shared-library" element={<SharedLibraryPage />} />
            <Route path="home-videos" element={<HomeVideosPage />} />
            <Route path="subtitles" element={<SubtitlesPage />} />
            <Route path="users" element={<UsersPage />} />
            <Route path="accounts" element={<AccountsPage />} />
            <Route path="bots" element={<BotsPage />} />
            <Route path="logs" element={<LogsPage />} />
            <Route path="logs/details" element={<LogDetailsPage />} />
            <Route path="auto-filter" element={<AutoFilterPage />} />
            <Route path="rules" element={<RulesPage />} />
            <Route path="library-folders" element={<LibraryFoldersPage />} />
            <Route path="sources" element={<TabbedScreens screens={sourceScreens()} />}>
              <Route index element={<Navigate to="files" replace />} />
              <Route path="files" element={<SourcesPage key="files" kind="files" />} />
              <Route path="news" element={<SourcesPage key="news" kind="news" />} />
            </Route>
            <Route path="settings" element={<TabbedScreens screens={settingsScreens()} />}>
              <Route index element={<Navigate to="connection" replace />} />
              <Route path="connection" element={<ConnectionPage />} />
              <Route path="addresses" element={<AwayPage />} />
              <Route path="telegram-api" element={<TelegramApiPage />} />
              <Route path="backup" element={<BackupPage />} />
              <Route path="cache" element={<CachePage />} />
            </Route>
            <Route path="local-files" element={<LocalFilesPage />} />
            <Route path="upload-pace" element={<UploadPacePage />} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Route>
        </Routes>
      </HashRouter>
    </Fragment>
  );
};
