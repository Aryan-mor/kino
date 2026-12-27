import { toast } from "sonner";
import { Notice } from "@/components/notice";
import { Page, Row, Section } from "@/components/page";
import { Switch } from "@/components/ui/switch";
import { SignInFirst } from "@/features/accounts/sign-in-first";
import { useService } from "@/features/service/use-service";
import { messageOf, useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { ChannelList } from "./channel-list";
import { Discover } from "./discover";
import { setSourcesOn, sourceActionPath, useSources } from "./queries";
import { RecentFiles } from "./recent-files";
import { RulesForm } from "./rules-form";
import type { SourcesKind } from "./schema";
import { viewOf, type SourcesView } from "./view";

const textsOf = (kind: SourcesKind) =>
  kind === "news"
    ? {
        title: t("News channels"),
        text: t(
          "These channels post a bot link instead of the film. Any free signed-in account opens the link and forwards the file into the library.",
        ),
        on: t("Opening bot links is on"),
        off: t("Opening bot links is off"),
      }
    : {
        title: t("Direct files"),
        text: t(
          "Give the signed-in Telegram account other channels that post the film itself. New files are copied into the library.",
        ),
        on: t("Copying from channels is on"),
        off: t("Copying from channels is off"),
      };

const Switches = ({ view }: { view: SourcesView }) => {
  const { kind, settings, summary, note, noAccountCanRead } = view;
  const { enabled, autoAdd } = settings;
  const texts = textsOf(kind);
  const { refetch } = useSources();
  const { busy, start } = useAction<"auto-add" | "enabled">();

  const turn = async (on: boolean) => {
    await setSourcesOn(kind, on);
    toast(
      on ? t("On. The first check starts now.") : t("Off. What was copied stays in the library."),
    );
    await refetch();
  };
  const setAutoAdd = async (on: boolean) => {
    await write(sourceActionPath(kind, "settings"), { autoAdd: on });
    await refetch();
  };

  return (
    <Section>
      <Row title={enabled ? texts.on : texts.off} text={summary}>
        <Switch
          aria-label={texts.title}
          checked={enabled}
          disabled={busy !== null}
          onCheckedChange={(on) => {
            start("enabled", () => turn(on));
          }}
        />
      </Row>
      {enabled && (
        <Row
          title={t("Add useful channels by themselves")}
          text={t(
            "Once a day one page is asked from the channel index, and a new channel the index announces is checked as it comes. A channel is added when a recent post looks useful. The signed-in account only opens the channel to check.",
          )}
        >
          <Switch
            aria-label={t("Add useful channels by themselves")}
            checked={autoAdd}
            disabled={busy !== null}
            onCheckedChange={(on) => {
              start("auto-add", () => setAutoAdd(on));
            }}
          />
        </Row>
      )}
      {noAccountCanRead && (
        <Notice tone="warn">{t("No signed-in account can read channels right now.")}</Notice>
      )}
      {note !== "" && <Notice>{note}</Notice>}
    </Section>
  );
};

const Content = ({ kind }: { kind: SourcesKind }) => {
  const { data, error } = useSources();
  const view = data && viewOf(kind, data);
  return (
    <>
      {error && <Notice tone="bad">{messageOf(error)}</Notice>}
      {view && (
        <>
          <Switches view={view} />
          <ChannelList view={view} />
          <Discover kind={kind} />
          <RulesForm kind={kind} settings={view.settings} />
          <RecentFiles view={view} />
        </>
      )}
    </>
  );
};

/** Other channels the library is filled from. */
export const SourcesPage = ({ kind }: { kind: SourcesKind }) => {
  const { telegram } = useService();
  const { title, text } = textsOf(kind);
  return (
    <Page title={title} text={text}>
      {telegram.length === 0 ? <SignInFirst /> : <Content kind={kind} />}
    </Page>
  );
};
