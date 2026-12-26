import { useState } from "react";
import { toast } from "sonner";
import { Page, Section } from "@/components/page";
import { IndexQuality } from "@/features/channel/index-quality";
import { useService } from "@/features/service/use-service";
import { t } from "@/lib/i18n";
import { AutoFilterForm } from "./auto-filter-form";
import { ExcludedTitles } from "./excluded-titles";

export const AutoFilterPage = () => {
  const { indexQualities, indexSkipCam } = useService();
  const [dirty, setDirty] = useState(false);
  return (
    <Page
      title={t("Auto-add filter")}
      text={t("Choose which trending titles are added to the library by themselves.")}
    >
      <IndexQuality picked={indexQualities} skipCam={indexSkipCam} />
      <Section>
        <AutoFilterForm
          path="/panel/auto-filter"
          saveLabel={t("Save")}
          onDirty={setDirty}
          onSaved={() => {
            toast(t("Saved"));
          }}
        />
      </Section>
      <ExcludedTitles rulesChanged={dirty} />
    </Page>
  );
};
