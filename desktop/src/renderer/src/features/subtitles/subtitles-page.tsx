import { useState } from "react";
import { toast } from "sonner";
import { confirm } from "@/components/confirm";
import { Page, Section } from "@/components/page";
import { SubtitleLanguageSelect } from "@/components/subtitle-language-select";
import { Button } from "@/components/ui/button";
import { useRefreshState } from "@/features/service/queries";
import { useService } from "@/features/service/use-service";
import { useAction } from "@/hooks/use-action";
import { useDraft } from "@/hooks/use-draft";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { ApiKeyField } from "./api-key-field";
import { SharedChannel } from "./shared-channel";

type KeyName = "gemini" | "opensubtitles" | "subdl";

const isTyped = (key: string | null): key is string => key !== null && key.trim() !== "";

const keyFields = () =>
  [
    {
      name: "subdl",
      label: t("SubDL API key"),
      help: t(
        "SubDL is a subtitle site. This key lets the program download a finished subtitle in your language for a saved title. Make a free account, open the API page, generate a key and paste it here. One key is enough. Extra keys go in the same box, separated by commas, and share the work when one key reaches its daily limit. Remove the key to skip SubDL.",
      ),
      link: { url: "https://subdl.com/panel/api", text: t("Open the SubDL API page") },
    },
    {
      name: "opensubtitles",
      label: t("OpenSubtitles API key"),
      help: t(
        "OpenSubtitles is a subtitle site that can tell which subtitle was made for exactly your file. Make a free account, open API consumers in your profile, create one and paste its key here. With a key alone the site allows about 5 downloads a day. Remove the key to skip OpenSubtitles.",
      ),
      link: {
        url: "https://www.opensubtitles.com/en/consumers",
        text: t("Open the OpenSubtitles API page"),
      },
    },
    {
      name: "gemini",
      label: t("Gemini API key"),
      help: t(
        "Gemini is Google's model. This key is used only when no subtitle in your language was found: an English subtitle is translated into your language. Sign in with a Google account, create an API key and paste it here. The key stays in this install's settings file and is not shown again. Remove the key to skip translation. A new key is checked, then applied after a restart.",
      ),
      link: { url: "https://aistudio.google.com/apikey", text: t("Open Google AI Studio") },
    },
  ] as const;

const NO_KEYS: Record<KeyName, string | null> = { subdl: null, opensubtitles: null, gemini: null };

export const SubtitlesPage = () => {
  const { language, subdlSet, opensubtitlesSet, geminiSet } = useService();
  const refresh = useRefreshState();
  const languages = useDraft(language.split(/[,;\s]+/).filter((code) => code !== ""));
  const [keys, setKeys] = useState(NO_KEYS);
  const { busy, start } = useAction<"remove" | "save">();
  const saved = { subdl: subdlSet, opensubtitles: opensubtitlesSet, gemini: geminiSet };
  const hasNewKey = Object.values(keys).some(isTyped);

  const finish = async () => {
    toast(t("Saved. Restart to use it."));
    await refresh();
  };

  const removeKey = async (name: KeyName, label: string) => {
    const agreed = await confirm({
      title: t("Remove {{name}}?", { name: label }),
      text: t("Saved titles stop using it after a restart."),
      button: t("Remove"),
      danger: true,
    });
    if (agreed) {
      await write("/panel/settings", { [name]: "" });
      setKeys({ ...keys, [name]: null });
      await finish();
    }
  };

  const save = async () => {
    await write("/panel/settings", {
      language: languages.value.join(","),
      ...Object.fromEntries(Object.entries(keys).filter(([, key]) => isTyped(key))),
    });
    setKeys(NO_KEYS);
    await finish();
    languages.reset();
  };

  return (
    <Page
      title={t("Subtitles")}
      text={t(
        "Pick every language to keep. The first one is preferred, and the arrows change the order. Leave none to skip subtitles.",
      )}
    >
      <Section title={t("Languages")}>
        <SubtitleLanguageSelect value={languages.value} onChange={languages.set} />
      </Section>
      <Section
        title={t("Keys for saved titles")}
        text={t(
          "A title marked as a favorite or requested in Kino is searched on Telegram for a subtitle in your language at the same quality, then on OpenSubtitles and SubDL. If none has it, an English subtitle is translated with your Gemini key. Other titles stay on the usual lookup. Restart to apply a new key.",
        )}
      >
        {keyFields().map(({ name, label, help, link }) => (
          <ApiKeyField
            key={name}
            label={label}
            help={help}
            link={link}
            saved={saved[name]}
            value={keys[name]}
            disabled={busy !== null}
            onChange={(value) => {
              setKeys({ ...keys, [name]: value });
            }}
            onRemove={() => {
              start("remove", () => removeKey(name, label));
            }}
          />
        ))}
      </Section>
      <SharedChannel />
      <div className="flex justify-end">
        <Button
          disabled={(!languages.dirty && !hasNewKey) || busy !== null}
          loading={busy === "save"}
          onClick={() => {
            start("save", save);
          }}
        >
          {busy === "save" && hasNewKey ? t("Checking the keys…") : t("Save")}
        </Button>
      </div>
    </Page>
  );
};
