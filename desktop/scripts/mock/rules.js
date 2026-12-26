const PATH = "/panel/rules";

const EVENTS = {
  find_subtitle: "file.added",
  translate_subtitle: "subtitle.missing",
  extract_subtitles: "file.added",
};

const defaults = () =>
  Object.entries(EVENTS).map(([action, event]) => ({
    event,
    action,
    when: { titles: "", qualities: [] },
    skip_languages: [],
  }));

let own = null;

const view = () => ({
  rules: own ?? defaults(),
  own: own !== null,
  actions: Object.entries(EVENTS).map(([id, event]) => ({
    id,
    event,
    ready: id !== "translate_subtitle",
  })),
});

export const reads = { [PATH]: view };

export const changes = {
  [PATH]: ({ rules }) => {
    own = rules;
    return view();
  },
};

/** Goes back to the default rules. It returns undefined for another path. */
export const resetRules = (pathname) => {
  if (pathname !== PATH) {
    return undefined;
  }
  own = null;
  return view();
};
