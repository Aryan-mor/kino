import { RefreshCw } from "lucide-react";
import { CopyField } from "@/components/copy-field";
import { Disclosure } from "@/components/disclosure";
import { Notice } from "@/components/notice";
import { Page, Row, Section } from "@/components/page";
import type { Tone } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { Switch } from "@/components/ui/switch";
import type { SharedLibrary } from "@/features/service/schema";
import { useService } from "@/features/service/use-service";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { ShareAccess } from "./share-access";
import { SwitchAccount } from "./switch-account";
import { TrustedKeys } from "./trusted-keys";
import { useSharedLibraryAction } from "./use-shared-library-action";

const statusOf = ({
  error,
  fingerprint,
  group,
}: SharedLibrary): { text: string; tone: Tone } | null => {
  if (error !== "") {
    return { text: t("The shared library is off: {{error}}", { error }), tone: "bad" };
  }
  if (fingerprint !== "") {
    return { text: t("Running."), tone: "ok" };
  }
  return group ? { text: t("Restart to start it."), tone: "warn" } : null;
};

const Status = ({ shared }: { shared: SharedLibrary }) => {
  const act = useSharedLibraryAction();
  const { busy, start } = useAction<"recheck">();
  const status = statusOf(shared);
  if (!status) {
    return null;
  }
  return (
    <Notice
      tone={status.tone}
      action={
        <Button
          size="sm"
          variant="outline"
          loading={busy !== null}
          onClick={() => {
            start("recheck", () => act("recheck"));
          }}
        >
          <RefreshCw />
          {t("Check again")}
        </Button>
      }
    >
      {status.text}
    </Notice>
  );
};

const Switches = ({ shared }: { shared: SharedLibrary }) => {
  const act = useSharedLibraryAction();
  const { busy, start } = useAction<"group" | "originals" | "subtitles">();
  const rows = [
    {
      action: "group",
      title: t("Repost new files with a signed caption"),
      checked: shared.group,
    },
    {
      action: "originals",
      title: t("Delete inbox files after they reach Ready"),
      checked: shared.deleteOriginals,
    },
    {
      action: "subtitles",
      title: t("Post found and translated subtitles under their videos"),
      checked: shared.shareSubtitles,
    },
  ] as const;
  return (
    <Section>
      {rows.map(({ action, title, checked }) => (
        <Row key={action} title={title}>
          <Switch
            aria-label={title}
            checked={checked}
            disabled={busy !== null}
            onCheckedChange={(on) => {
              start(action, () => act(action, { on }));
            }}
          />
        </Row>
      ))}
      {shared.fingerprint !== "" && (
        <CopyField label={t("This installation")} value={shared.fingerprint} />
      )}
    </Section>
  );
};

export const SharedLibraryPage = () => {
  const shared = useService().forum;
  if (!shared) {
    return (
      <Page
        title={t("Shared library")}
        text={t("The shared library is not available in this run.")}
      />
    );
  }
  return (
    <Page
      title={t("Shared library")}
      text={t(
        "Several installations can use this one channel. A new file is posted again with a signed line, so the others can trust it.",
      )}
    >
      <Status shared={shared} />
      <Switches shared={shared} />
      <TrustedKeys keys={shared.trusted.filter(({ own }) => !own)} />
      <Disclosure title={t("Advanced: use the library with another Telegram account")}>
        <SwitchAccount />
        <ShareAccess />
      </Disclosure>
    </Page>
  );
};
