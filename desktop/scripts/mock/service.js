import http from "node:http";
import * as backup from "./backup.js";
import * as panel from "./data.js";
import * as explore from "./explore.js";
import * as folders from "./folders.js";
import * as requests from "./requests.js";
import * as rules from "./rules.js";
import * as setup from "./setup.js";
import * as users from "./users.js";

const reads = {
  ...panel.reads,
  ...requests.reads,
  ...explore.reads,
  ...setup.reads,
  ...users.reads,
  ...backup.reads,
  ...rules.reads,
  ...folders.reads,
};
const changes = {
  ...panel.changes,
  ...requests.changes,
  ...setup.changes,
  ...users.changes,
  ...backup.changes,
  ...rules.changes,
  ...folders.changes,
};

const CODE = "0".repeat(32);
// Long enough that waitForReturn sees the service leave, short enough that it sees it come back.
const AWAY_MS = 2500;
let awayUntil = 0;

const goAway = () => {
  awayUntil = Date.now() + AWAY_MS;
};

const readBody = async (request) => {
  const parts = await Array.fromAsync(request);
  const text = Buffer.concat(parts).toString("utf8");
  return text === "" ? {} : JSON.parse(text);
};

const answerFor = async (request, { pathname, searchParams }, isFirstStart) => {
  if (Date.now() < awayUntil) {
    return { status: 503, body: { error: "starting" } };
  }
  if (pathname === "/panel/session") {
    const body = {
      code: CODE,
      setup: isFirstStart && setup.isSettingUp(),
      version: panel.version(),
    };
    return { status: 200, body };
  }
  if (searchParams.get("code") !== CODE) {
    return { status: 403, body: { error: "the code is not right" } };
  }
  if (request.method === "POST") {
    const change =
      changes[pathname] ??
      explore.changes[pathname] ??
      users.changeFor(pathname) ??
      requests.decisionFor(pathname) ??
      requests.filesFor(pathname) ??
      (() => ({ ok: true }));
    const body = change(await readBody(request));
    if (pathname === "/panel/restart" || pathname === "/panel/update") {
      goAway();
    }
    return { status: 200, body };
  }
  if (request.method === "DELETE") {
    const body =
      users.removeUser(pathname) ??
      rules.resetRules(pathname) ??
      explore.removeFile(pathname) ??
      requests.removeRequest(pathname);
    return { status: 200, body };
  }
  const read = reads[pathname] ?? requests.seasonsFor(pathname) ?? explore.streamFor(pathname);
  return read
    ? { status: 200, body: read(searchParams) }
    : { status: 404, body: { error: "not found" } };
};

/**
 * Starts a service with made-up data on a free port, and gives its address. A first start shows the
 * setup before everything else.
 */
export const startMockService = async ({ isFirstStart = false } = {}) => {
  const server = http.createServer((request, response) => {
    const url = new URL(request.url, "http://localhost");
    void answerFor(request, url, isFirstStart).then(({ status, body }) => {
      response.writeHead(status, { "Content-Type": "application/json" });
      response.end(JSON.stringify(body));
    });
  });
  await new Promise((resolve) => {
    server.listen(0, "127.0.0.1", resolve);
  });
  return `http://127.0.0.1:${server.address().port}`;
};
