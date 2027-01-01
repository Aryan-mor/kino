import { Play, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { confirm } from "@/components/confirm";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { day, fileSize, joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import { remove } from "@/lib/service";
import { languageNames } from "./languages";
import { useRefreshRequests } from "./queries";
import type { LibraryFile } from "./schema";
import { episodeCode } from "./title";

const listed = (codes: string[], sentence: (list: string) => string) =>
  codes.length === 0 ? "" : sentence(languageNames(codes));

const tracks = ({ audio, subtitles, extraSubtitles }: LibraryFile) =>
  joined([
    listed(audio, (list) => t("Sound: {{list}}", { list })),
    listed(subtitles, (list) => t("Subtitles in the file: {{list}}", { list })),
    listed(extraSubtitles, (list) => t("Subtitles beside it: {{list}}", { list })),
  ]);

/** Opens a file in a video player of this computer. */
export const openInPlayer = async (id: string) => {
  if (!(await window.desktop.playFile(id))) {
    toast.error(t("No video player was found. Install VLC and try again."));
  }
};

const FileActions = ({ id, name, deletable }: LibraryFile) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"play" | "delete">();
  const deleteFile = async () => {
    const agreed = await confirm({
      title: t("Delete this file?"),
      text: t(
        "{{name}} is deleted from your Telegram channel, with the post it was made from and the subtitles Kino posted under it. This cannot be undone.",
        { name },
      ),
      button: t("Delete"),
      danger: true,
    });
    if (agreed) {
      await remove(`/panel/explore/files/${id}`);
      toast(t("File deleted"));
      await refresh();
    }
  };
  return (
    <div className="flex shrink-0 items-center gap-1">
      <Button
        size="sm"
        variant="outline"
        aria-label={t("Play {{name}}", { name })}
        loading={busy === "play"}
        disabled={busy !== null}
        onClick={() => {
          start("play", () => openInPlayer(id));
        }}
      >
        {busy !== "play" && <Play />}
        {t("Play")}
      </Button>
      {deletable && (
        <Button
          size="icon"
          variant="ghost"
          aria-label={t("Delete {{name}}", { name })}
          loading={busy === "delete"}
          disabled={busy !== null}
          onClick={() => {
            start("delete", deleteFile);
          }}
        >
          {busy !== "delete" && <Trash2 />}
        </Button>
      )}
    </div>
  );
};

export const FileRow = ({ file }: { file: LibraryFile }) => {
  const { name, season, episode, quality, size, seconds, addedAt, deletable } = file;
  return (
    <li className="flex flex-wrap items-start gap-3 rounded-lg border p-3">
      <div className="min-w-0 flex-1 basis-64 space-y-1">
        <p className="text-sm font-medium break-all" dir="auto">
          {episode > 0 && (
            <span className="me-2 tabular-nums">{episodeCode({ season, episode })}</span>
          )}
          {name}
        </p>
        <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          {quality !== "" && <StatusBadge>{quality}</StatusBadge>}
          {!deletable && <StatusBadge>{t("On this computer")}</StatusBadge>}
          <span>
            {joined([
              fileSize(size),
              seconds > 0 ? t("{{n}} min", { n: Math.round(seconds / 60) }) : "",
              t("Added {{date}}", { date: day(addedAt) }),
            ])}
          </span>
        </div>
        <p className="text-xs text-muted-foreground">{tracks(file)}</p>
      </div>
      <FileActions {...file} />
    </li>
  );
};

/** Files of the library, with what is inside each, to play or delete. */
export const FileList = ({ files }: { files: LibraryFile[] }) => (
  <ul className="space-y-2">
    {files.map((file) => (
      <FileRow key={file.id} file={file} />
    ))}
  </ul>
);
