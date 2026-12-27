import { useEffect, useState } from "react";
import { confirm } from "@/components/confirm";
import { CopyField } from "@/components/copy-field";
import { Notice } from "@/components/notice";
import { Section } from "@/components/page";
import { ProgressSteps } from "@/components/progress-steps";
import { Button } from "@/components/ui/button";
import { useJob, useRefreshState } from "@/features/service/queries";
import { useService } from "@/features/service/use-service";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";

/** The public channel this installation shares its subtitles in. */
export const SharedChannel = () => {
  const { subtitleChannel } = useService();
  const refresh = useRefreshState();
  const { data: job, refetch } = useJob();
  const { busy, start } = useAction<"create" | "remove">();
  const [started, setStarted] = useState(false);
  const running = job?.running === true;
  const finished = started && !running;

  useEffect(() => {
    if (finished) {
      void refresh();
    }
  }, [finished, refresh]);

  if (!subtitleChannel) {
    return null;
  }
  const { available, link } = subtitleChannel;

  const create = () => {
    start("create", async () => {
      await write("/panel/subtitle-channel/create", {});
      setStarted(true);
      await refetch();
    });
  };

  const remove = () => {
    start("remove", async () => {
      const agreed = await confirm({
        title: t("Stop posting subtitles to this channel?"),
        text: t("The channel and what is in it stay on Telegram."),
        button: t("Remove"),
        danger: true,
      });
      if (agreed) {
        await write("/panel/subtitle-channel/remove", {});
        setStarted(false);
        await refresh();
      }
    });
  };

  return (
    <Section
      title={t("Shared subtitle channel")}
      text={t(
        "Subtitles found, translated or taken out of your videos are posted to a public channel of yours, and other people who use Kino can find them. Looking up what others posted needs no channel.",
      )}
      actions={
        link === "" ? (
          <Button
            size="sm"
            disabled={!available || running}
            loading={busy !== null}
            onClick={create}
          >
            {t("Create channel")}
          </Button>
        ) : (
          <Button size="sm" variant="ghost" loading={busy !== null} onClick={remove}>
            {t("Remove")}
          </Button>
        )
      }
    >
      {!available && <Notice tone="warn">{t("Sign in a Telegram account first.")}</Notice>}
      {link !== "" && <CopyField label={t("Public link")} value={link} />}
      {started && job && (
        <>
          <ProgressSteps lines={job.progress} />
          {job.error !== "" && <Notice tone="bad">{job.error}</Notice>}
        </>
      )}
    </Section>
  );
};
