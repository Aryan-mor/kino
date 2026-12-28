import { useState } from "react";
import { EmptyNote, ErrorNote, Row, Section } from "@/components/page";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { messageOf, useAction } from "@/hooks/use-action";
import { t } from "@/lib/i18n";
import { write } from "@/lib/service";
import { useRefreshRequests, useRequests } from "./queries";
import { statusNames } from "./request-status";
import { RequestTable } from "./request-table";
import { REQUEST_STATUSES, type TitleRef } from "./schema";
import { TitleDialog } from "./title-dialog";

const FILTERS = ["all", ...REQUEST_STATUSES] as const;

const ApprovalSwitch = ({ required }: { required: boolean }) => {
  const refresh = useRefreshRequests();
  const { busy, start } = useAction<"save">();
  const label = t("Approve requests of other users");
  return (
    <Row title={label} text={t("Requests of people who are not administrators wait for your yes.")}>
      <Switch
        aria-label={label}
        checked={required}
        disabled={busy !== null}
        onCheckedChange={(checked) => {
          start("save", async () => {
            await write("/panel/requests/approval", { required: checked });
            await refresh();
          });
        }}
      />
    </Row>
  );
};

/** Every request, with a tab for each status. */
export const RequestList = () => {
  const { data, error } = useRequests();
  const [filter, setFilter] = useState<string>("all");
  // Kept here, not in a row: a row leaves its tab when the status of its request changes.
  const [opened, setOpened] = useState<TitleRef | null>(null);
  // A read that fails later keeps what is shown, and the dialog that is open over it.
  if (!data) {
    return error && <ErrorNote>{messageOf(error)}</ErrorNote>;
  }
  const requestsIn = (tab: string) =>
    tab === "all" ? data.items : data.items.filter(({ status }) => status === tab);
  const names = { all: t("All"), ...statusNames() };
  const shown = requestsIn(filter);
  return (
    <Section title={t("Requests")}>
      {error && <ErrorNote>{messageOf(error)}</ErrorNote>}
      <ApprovalSwitch required={data.approvalRequired} />
      <Tabs value={filter} onValueChange={setFilter}>
        <TabsList className="h-auto flex-wrap">
          {FILTERS.map((tab) => (
            <TabsTrigger key={tab} value={tab}>
              {names[tab]}
              <span className="text-xs text-muted-foreground tabular-nums">
                {requestsIn(tab).length}
              </span>
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value={filter}>
          {shown.length > 0 ? (
            <RequestTable requests={shown} onOpen={setOpened} />
          ) : (
            <EmptyNote>{t("No requests here. Search for a title above to add one.")}</EmptyNote>
          )}
        </TabsContent>
      </Tabs>
      {opened && (
        <TitleDialog
          title={opened}
          open
          onOpenChange={() => {
            setOpened(null);
          }}
        />
      )}
    </Section>
  );
};
