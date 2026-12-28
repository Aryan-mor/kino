import { isolated, t, uiLanguage } from "@/lib/i18n";

const nameOf = (names: Intl.DisplayNames, code: string) => {
  if (code === "" || code === "und") {
    return t("Unknown language");
  }
  try {
    return names.of(code) ?? code;
  } catch {
    // The files name their languages themselves, and not every name is a real code.
    return code;
  }
};

/** "Persian, English", in the language of the app. */
export const languageNames = (codes: string[]) => {
  const names = new Intl.DisplayNames([uiLanguage()], { type: "language" });
  return isolated([...new Set(codes.map((code) => nameOf(names, code)))].join(", "));
};
