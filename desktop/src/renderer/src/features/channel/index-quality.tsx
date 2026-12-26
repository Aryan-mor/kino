import { CheckGroup, CheckOption } from "@/components/check-option";
import { Row, Section } from "@/components/page";
import { Switch } from "@/components/ui/switch";
import { useRefreshState } from "@/features/service/queries";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";

/** The picture sizes, as the service names them. */
export const qualityOptions = (): { id: string; label: string }[] => [
  { id: "480", label: t("≤ 480p") },
  { id: "720", label: t("720p") },
  { id: "1080", label: t("1080p") },
  { id: "2k", label: t("2K") },
  { id: "4k", label: t("4K ≤") },
];

interface IndexQualityProps {
  picked: string[];
  skipCam?: boolean;
  /** When set, the choice stays in the setup answers instead of being saved at once. */
  onPick?: (qualities: string[], skipCam: boolean) => void;
}

/** Which picture sizes the library keeps, and whether CAM/TS/Screener copies are skipped. */
export const IndexQuality = ({ picked, skipCam = false, onPick }: IndexQualityProps) => {
  const refresh = useRefreshState();
  const { busy, start } = useAction<"save">();
  const sizes = qualityOptions();
  const save = (qualities: string[], nextSkipCam = skipCam) => {
    if (onPick) {
      onPick(qualities, nextSkipCam);
      return;
    }
    start("save", async () => {
      await write("/panel/index-quality", {
        qualities: qualities.length === sizes.length ? [] : qualities,
        skipCam: nextSkipCam,
      });
      await refresh();
    });
  };
  return (
    <Section
      title={t("Index quality")}
      text={t(
        "Pick which picture sizes are indexed. All keeps every file. A picked list leaves other sizes out of the library, out of subtitle extraction, out of mirrors, and out of copies from other channels. They return if you widen the list. A file with no size in the name is measured, and kept only when that size is picked. Music stays.",
      )}
    >
      <div className="flex flex-wrap gap-x-4 gap-y-2">
        <CheckOption
          label={t("All")}
          disabled={busy !== null}
          checked={picked.length === 0}
          onChange={(all) => {
            if (all) {
              save([]);
            }
          }}
        />
        <CheckGroup
          options={sizes}
          value={picked}
          disabled={busy !== null}
          onChange={(qualities) => {
            save(qualities);
          }}
        />
      </div>
      <div className="border-t pt-3">
        <Row
          title={t("Skip CAM / TS / Screener releases")}
          text={t(
            "Leave out camcorder, telesync, telecine, screener and workprint copies, even when their resolution is allowed.",
          )}
        >
          <Switch
            aria-label={t("Skip CAM / TS / Screener releases")}
            checked={skipCam}
            disabled={busy !== null}
            onCheckedChange={(checked) => {
              save(picked, checked);
            }}
          />
        </Row>
      </div>
    </Section>
  );
};
