import { useQuery } from "@tanstack/react-query";
import { Plus, Search } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { EmptyNote, ErrorNote } from "@/components/page";
import { StatusBadge } from "@/components/status-badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { messageOf, useAction } from "@/hooks/use-action";
import { fileSize } from "@/lib/format";
import { t } from "@/lib/i18n";
import { ask, write } from "@/lib/service";
import { filesSchema, type Discovered, type TelegramFile } from "./schema";

type Movie = Pick<Discovered, "tmdbId" | "title">;

const FileRow = ({
  file,
  disabled,
  loading,
  onAdd,
}: {
  file: TelegramFile;
  disabled: boolean;
  loading: boolean;
  onAdd: () => void;
}) => (
  <li className="flex items-start gap-3 rounded-lg border p-3">
    <div className="min-w-0 flex-1 space-y-1">
      <p className="text-sm font-medium break-all" dir="auto">
        {file.name}
      </p>
      <p className="line-clamp-2 text-xs break-all text-muted-foreground" dir="auto">
        {file.caption}
      </p>
      <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <span>{fileSize(file.size)}</span>
        {file.quality !== "" && <StatusBadge>{file.quality}</StatusBadge>}
        {file.cam && <StatusBadge tone="warn">{t("Cam recording")}</StatusBadge>}
        {file.have && <StatusBadge tone="ok">{t("In the library")}</StatusBadge>}
      </div>
    </div>
    {!file.have && (
      <Button
        size="sm"
        aria-label={t("Add {{name}}", { name: file.name })}
        disabled={disabled}
        loading={loading}
        onClick={onAdd}
      >
        {!loading && <Plus />}
        {t("Add this file")}
      </Button>
    )}
  </li>
);

const Files = ({ movie, onDone }: { movie: Movie; onDone: () => void }) => {
  const path = `/panel/movies/${String(movie.tmdbId)}`;
  // A POST, because searching Telegram takes longer than a read may. Each opening searches anew.
  const { data, error } = useQuery({
    queryKey: ["service", "files", movie.tmdbId],
    queryFn: () => ask(`${path}/files`, {}, filesSchema),
    gcTime: 0,
    staleTime: Infinity,
  });
  const { busy, start } = useAction<string>();
  if (error) {
    return <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  if (!data) {
    return <EmptyNote>{t("Searching Telegram. This can take two minutes.")}</EmptyNote>;
  }
  if (data.items.length === 0) {
    return <EmptyNote>{t("Nothing found")}</EmptyNote>;
  }
  const add = (id: string) => {
    start(id, async () => {
      await write(`${path}/take`, { id });
      toast(t("Copying {{title}}. It shows up in the library in a few minutes.", movie));
      onDone();
    });
  };
  return (
    <ul className="max-h-96 space-y-2 overflow-y-auto">
      {data.items.map((file) => (
        <FileRow
          key={file.id}
          file={file}
          disabled={busy !== null}
          loading={busy === file.id}
          onAdd={() => {
            add(file.id);
          }}
        />
      ))}
    </ul>
  );
};

/** Lists the files Telegram has of a film that is in the library, to add a better one. */
export const FilesDialog = ({ movie }: { movie: Movie }) => {
  const [open, setOpen] = useState(false);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button
          size="sm"
          variant="outline"
          aria-label={t("Find another file of {{title}}", { title: movie.title })}
        >
          <Search />
          {t("Find another file")}
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("Other files of {{title}}", { title: movie.title })}</DialogTitle>
          <DialogDescription>
            {t("The file you pick is added beside the one you have. Nothing is deleted.")}
          </DialogDescription>
        </DialogHeader>
        <Files
          movie={movie}
          onDone={() => {
            setOpen(false);
          }}
        />
      </DialogContent>
    </Dialog>
  );
};
