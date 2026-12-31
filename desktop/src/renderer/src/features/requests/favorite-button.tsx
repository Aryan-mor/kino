import { useQueryClient } from "@tanstack/react-query";
import { Heart } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { ask } from "@/lib/service";
import { libraryFilesKey, useLibraryFiles } from "./queries";
import { favoriteSchema, type LibraryFiles, type TitleRef } from "./schema";

/** Marks a title as a favorite, or takes the mark away. */
export const FavoriteButton = ({ mediaType, tmdbId }: TitleRef) => {
  const client = useQueryClient();
  const favorite = useLibraryFiles(mediaType, tmdbId).data?.favorite;
  const { busy, start } = useAction<"favorite">();
  // An older service does not say, and cannot keep a mark from here.
  if (favorite === undefined) {
    return null;
  }
  const change = async () => {
    const saved = await ask(
      "/panel/explore/favorite",
      { type: mediaType, tmdb: tmdbId, favorite: !favorite },
      favoriteSchema,
    );
    const key = libraryFilesKey(mediaType, tmdbId);
    // A read that started before the change would bring the old mark back.
    await client.cancelQueries({ queryKey: key, exact: true });
    client.setQueryData<LibraryFiles>(key, (data) => data && { ...data, ...saved });
  };
  return (
    <Button
      size="sm"
      variant="outline"
      loading={busy === "favorite"}
      onClick={() => {
        start("favorite", change);
      }}
    >
      {busy !== "favorite" && <Heart className={favorite ? "fill-current text-red-500" : ""} />}
      {favorite ? t("Remove from favorites") : t("Add to favorites")}
    </Button>
  );
};
