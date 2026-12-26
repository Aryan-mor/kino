import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { toast } from "sonner";
import { z } from "zod";
import { FolderList } from "@/components/folder-list";
import { Notice } from "@/components/notice";
import { ErrorNote, Page, Section } from "@/components/page";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { BuiltInOnly } from "@/features/service/built-in-only";
import { messageOf } from "@/hooks/use-action";
import { clockTime, count, fileSize, joined } from "@/lib/format";
import { t } from "@/lib/i18n";
import { ask, read } from "@/lib/service";
import { list, number, text } from "@/lib/service-schema";

const PATH = "/panel/library-folders";
const QUERY_KEY = ["service", "library-folders"];

const foldersSchema = z.object({
  folders: list(z.object({ path: z.string(), files: number, bytes: number, error: text })),
  scanned: number,
});

const Folders = () => {
  const client = useQueryClient();
  const { data, error } = useQuery({
    queryKey: QUERY_KEY,
    queryFn: () => read(PATH, foldersSchema),
    refetchInterval: 5000,
  });
  const change = async (body: { add: string } | { remove: string }) => {
    client.setQueryData(QUERY_KEY, await ask(PATH, body, foldersSchema));
  };
  if (error) {
    return <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  if (!data) {
    return <Skeleton className="h-40" />;
  }
  return (
    <Section
      title={t("Folders")}
      text={
        data.scanned > 0 ? t("Scanned at {{time}}", { time: clockTime(data.scanned) }) : undefined
      }
    >
      <FolderList
        folders={data.folders.map(({ path, error: problem, files, bytes }) => ({
          path,
          error: problem,
          summary: joined([count(files, "video"), fileSize(bytes)]),
        }))}
        empty={t("No folder yet. Add the folder that holds your films or series.")}
        placeholder="D:\Library\Movie"
        onAdd={async (add) => {
          await change({ add });
          toast(t("Folder added. Scanning it now."));
        }}
        onRemove={(remove) => change({ remove })}
      />
    </Section>
  );
};

/** Folders of this computer whose videos are part of the library without being uploaded. */
export const LibraryFoldersPage = () => (
  <Page
    title={t("Play from this computer")}
    text={t(
      "The videos in these folders are in your library beside the ones in Telegram. They are played from this computer and never uploaded, so they are there only while it is on.",
    )}
  >
    <BuiltInOnly>{() => <Folders />}</BuiltInOnly>
    <Notice
      action={
        <Button size="sm" variant="outline" asChild>
          <Link to="/local-files">{t("Local files")}</Link>
        </Button>
      }
    >
      {t("To move videos into your Telegram channel instead, use Local files.")}
    </Notice>
  </Page>
);
