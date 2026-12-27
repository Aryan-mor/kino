import { useState } from "react";
import type { z } from "zod";
import { Notice } from "@/components/notice";
import { EmptyNote, Row, Section } from "@/components/page";
import { Pages } from "@/components/pages";
import { StatusBadge } from "@/components/status-badge";
import { TelegramLink } from "@/components/telegram-link";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Table, TableBody, TableCell, TableRow } from "@/components/ui/table";
import { discoverSchema } from "@/features/sources/schema";
import { messageOf, useAction } from "@/hooks/use-action";
import { joined } from "@/lib/format";
import { isolated, t } from "@/lib/i18n";
import { ask } from "@/lib/service";
import type { Answers } from "./answers";
import { Step, StepActions } from "./step";

type Suggestions = z.infer<typeof discoverSchema>;
type Kind = "direct" | "news";

const inviteLink = (raw: string) => {
  const value = raw.trim().toLowerCase();
  return value.startsWith("+") || value.includes("t.me/+") || value.includes("joinchat");
};

const channelsOf = (answers: Answers, kind: Kind) =>
  kind === "news" ? answers.newsChannels : answers.directChannels;

interface SuggestionActionProps {
  channel: string;
  added: boolean;
  disabled: boolean;
  onAdd: (channel: string) => void;
  onRemove: (channel: string) => void;
}

/** The chosen channels are listed far below, so the row itself says that it was added. */
const SuggestionAction = ({ channel, added, disabled, onAdd, onRemove }: SuggestionActionProps) => {
  if (added) {
    return (
      <div className="flex items-center justify-end gap-2">
        <StatusBadge tone="ok">{t("Added")}</StatusBadge>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            onRemove(channel);
          }}
        >
          {t("Remove")}
        </Button>
      </div>
    );
  }
  return (
    <Button
      size="sm"
      variant="ghost"
      // A channel behind an invite link cannot be read without joining it.
      disabled={disabled || inviteLink(channel)}
      onClick={() => {
        onAdd(channel);
      }}
    >
      {t("Add")}
    </Button>
  );
};

const KindBlock = ({
  kind,
  answers,
  auto,
  onChange,
}: {
  kind: Kind;
  answers: Answers;
  auto: boolean;
  onChange: (part: Partial<Answers>) => void;
}) => {
  const on = kind === "news" ? answers.newsOn : answers.directOn;
  const autoAdd = kind === "news" ? answers.newsAutoAdd : answers.directAutoAdd;
  const channels = channelsOf(answers, kind);
  const tag = kind === "news" ? "news" : "direct-file";
  const title = kind === "news" ? t("News") : t("Direct File");
  const [typed, setTyped] = useState("");
  const [problem, setProblem] = useState("");
  const [found, setFound] = useState<Suggestions | null>(null);
  const { busy, start } = useAction<"search">();

  const setOn = (next: boolean) => {
    if (kind === "news") {
      onChange({
        newsOn: next,
        newsAutoAdd: next && !answers.newsAutoAddTouched ? true : answers.newsAutoAdd,
      });
      return;
    }
    onChange({
      directOn: next,
      directAutoAdd: next && !answers.directAutoAddTouched ? true : answers.directAutoAdd,
    });
  };

  const setAutoAdd = (next: boolean) => {
    if (kind === "news") {
      onChange({ newsAutoAdd: next, newsAutoAddTouched: true });
      return;
    }
    onChange({ directAutoAdd: next, directAutoAddTouched: true });
  };

  const setChannels = (next: string[]) => {
    onChange(kind === "news" ? { newsChannels: next } : { directChannels: next });
  };

  const removeChannel = (channel: string) => {
    setChannels(channels.filter((item) => item !== channel));
  };

  const addChannel = (raw: string) => {
    const channel = raw.trim();
    if (channel === "") {
      return;
    }
    if (inviteLink(channel) || channel.startsWith("+")) {
      setProblem(
        t(
          "A public channel is @name. For a private one, forward a message to @id_bot or @getidsbot. An invite link does not work.",
        ),
      );
      return;
    }
    setProblem("");
    if (!channels.includes(channel)) {
      setChannels([...channels, channel]);
    }
    setTyped("");
  };

  const search = (page: number) => {
    start("search", async () => {
      setProblem("");
      try {
        setFound(await ask("/setup/sources/discover", { tag, page }, discoverSchema));
      } catch (error) {
        setProblem(messageOf(error));
      }
    });
  };

  return (
    <Section>
      <Row title={title}>
        <Switch aria-label={title} checked={on} onCheckedChange={setOn} />
      </Row>
      {on && (
        <>
          <Row
            title={t("Add useful channels by themselves")}
            text={t(
              "Once a day one page is asked from the channel index, and a new channel the index announces is checked as it comes. A channel is added when a recent post looks useful. The signed-in account only opens the channel to check.",
            )}
          >
            <Switch
              aria-label={t("Add useful channels by themselves")}
              checked={autoAdd}
              onCheckedChange={setAutoAdd}
            />
          </Row>
          {auto && (
            <Section
              title={t("Suggested channels")}
              text={t("Channels other people have marked for this")}
              actions={
                <Button
                  size="sm"
                  variant="outline"
                  loading={busy !== null}
                  onClick={() => {
                    search(1);
                  }}
                >
                  {t("Search")}
                </Button>
              }
            >
              {found && found.items.length > 0 && (
                <Table>
                  <TableBody>
                    {found.items.map((item) => (
                      <TableRow key={item.ref}>
                        <TableCell className="wrap-anywhere whitespace-normal">
                          <div className="flex items-center gap-1 font-medium">
                            <span>{item.title === "" ? item.ref : item.title}</span>
                            <TelegramLink username={item.ref} />
                          </div>
                          <div className="text-xs text-muted-foreground">
                            {joined([
                              isolated(item.ref),
                              String(item.score),
                              t("{{count}} members", { count: item.members }),
                            ])}
                          </div>
                        </TableCell>
                        <TableCell className="text-end">
                          <SuggestionAction
                            channel={item.ref}
                            added={channels.includes(item.ref)}
                            disabled={busy !== null}
                            onAdd={addChannel}
                            onRemove={removeChannel}
                          />
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
              {found?.items.length === 0 && problem === "" && (
                <EmptyNote>{t("Nothing on this page.")}</EmptyNote>
              )}
              {found && found.pages > 1 && (
                <Pages
                  page={found.page}
                  pages={found.pages}
                  disabled={busy !== null}
                  onPage={search}
                />
              )}
            </Section>
          )}
          <Section title={t("Channels")}>
            <form
              className="flex gap-2"
              onSubmit={(event) => {
                event.preventDefault();
                addChannel(typed);
              }}
            >
              <Input
                dir="ltr"
                aria-label={t("Add channel")}
                value={typed}
                placeholder={t("@channel or -100…")}
                onChange={(event) => {
                  setTyped(event.target.value);
                }}
              />
              <Button type="submit" disabled={typed.trim() === ""}>
                {t("Add channel")}
              </Button>
            </form>
            {channels.length === 0 ? (
              <EmptyNote>
                {kind === "news" ? t("No news channel yet.") : t("No channel yet. Add one above.")}
              </EmptyNote>
            ) : (
              <ul className="space-y-1 text-sm">
                {channels.map((channel) => (
                  <li key={channel} className="flex items-center justify-between gap-2">
                    <span dir="ltr">{channel}</span>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        removeChannel(channel);
                      }}
                    >
                      {t("Remove")}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </Section>
        </>
      )}
      {problem !== "" && <Notice tone="bad">{problem}</Notice>}
    </Section>
  );
};

interface SourcesStepProps {
  answers: Answers;
  auto: boolean;
  onChange: (part: Partial<Answers>) => void;
  onBack: () => void;
  onNext: () => void;
}

/** Direct File and News channels, chosen before the first install. */
export const SourcesStep = ({ answers, auto, onChange, onBack, onNext }: SourcesStepProps) => (
  <Step
    title={t("Channels")}
    text={t(
      "Copy films from other channels, or open bot links from news channels. Both stay off until you turn them on.",
    )}
  >
    <KindBlock kind="direct" answers={answers} auto={auto} onChange={onChange} />
    <KindBlock kind="news" answers={answers} auto={auto} onChange={onChange} />
    <StepActions>
      <Button variant="ghost" onClick={onBack}>
        {t("Back")}
      </Button>
      <Button onClick={onNext}>{t("Continue")}</Button>
    </StepActions>
  </Step>
);
