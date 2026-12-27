import { Button } from "@/components/ui/button";
import { t } from "@/lib/i18n";

interface PagesProps {
  page: number;
  pages: number;
  disabled?: boolean;
  onPage: (page: number) => void;
}

/** The next page is read from its start, not from where the buttons are. */
const showTop = (button: Element) => {
  button.closest('[data-slot="card"]')?.scrollIntoView({ block: "start" });
};

/** Goes to the page before or after the one that is shown. */
export const Pages = ({ page, pages, disabled = false, onPage }: PagesProps) => (
  <div className="flex items-center justify-end gap-2">
    <Button
      size="sm"
      variant="outline"
      disabled={disabled || page <= 1}
      onClick={(event) => {
        showTop(event.currentTarget);
        onPage(page - 1);
      }}
    >
      {t("Previous")}
    </Button>
    <span className="text-xs text-muted-foreground">
      {t("Page {{page}} of {{pages}}", { page, pages })}
    </span>
    <Button
      size="sm"
      variant="outline"
      disabled={disabled || page >= pages}
      onClick={(event) => {
        showTop(event.currentTarget);
        onPage(page + 1);
      }}
    >
      {t("Next")}
    </Button>
  </div>
);
