import type { Connection, RemoteServer } from "@shared/connection";
import type { ServiceRequest, ServiceResponse } from "@shared/desktop-api";
import { z } from "zod";
import { send } from "./http";
import { environmentAddress, isInstalled, localAddress } from "./install-folder";
import { forgetServer, loadServer, saveServer } from "./saved-server";

const answerSchema = z.object({ code: z.string(), setup: z.boolean(), version: z.string() });

interface Look {
  connection: Connection;
  code: string | null;
}

let remote: RemoteServer | null = null;
let known: { address: string; code: string } | null = null;

const address = () => remote?.address ?? localAddress();

const refused = (): Connection =>
  remote ? { kind: "denied", address: address() } : { kind: "outdated", address: address() };

const silent = (): Connection =>
  remote || isInstalled() || environmentAddress() !== undefined
    ? { kind: "offline", address: address(), local: remote === null }
    : { kind: "missing" };

const look = async (): Promise<Look> => {
  const { status, body } = await send(address(), remote?.code ?? null, {
    method: "GET",
    path: "/panel/session",
  });
  if (status === null) {
    return { connection: silent(), code: null };
  }
  const answer = answerSchema.safeParse(status === 200 ? body : null);
  if (!answer.success) {
    // 5xx comes from a service that is still starting, so it is not a wrong code or an old version.
    return { connection: status >= 500 ? silent() : refused(), code: null };
  }
  const { code, setup, version } = answer.data;
  return {
    code,
    connection: {
      kind: setup ? "setup" : "running",
      address: address(),
      local: remote === null,
      version,
    },
  };
};

/**
 * Loads the server chosen last time, unless the environment names one. Call it once, before
 * anything else here.
 */
export const restore = async () => {
  remote = environmentAddress() === undefined ? await loadServer() : null;
};

/** Asks the service who it is, and remembers its code. */
export const connect = async (): Promise<Connection> => {
  const { connection, code } = await look();
  known = code === null ? null : { address: address(), code };
  return connection;
};

const currentCode = async () => {
  if (known?.address !== address()) {
    await connect();
  }
  return known?.code ?? null;
};

const sendNow = async (code: string | null, wanted: ServiceRequest) => {
  const from = address();
  return { answer: await send(from, code, wanted), from };
};

/**
 * Sends a request and also tells which service answered it, for an answer that only makes sense
 * there. The person can change the server while a request runs.
 */
export const requestFrom = async (wanted: ServiceRequest) => {
  const code = await currentCode();
  const first = await sendNow(code, wanted);
  if (first.answer.status !== 403) {
    return first;
  }
  // The service may have been installed again with a new code. Every other refusal stays the same.
  await connect();
  const fresh = await currentCode();
  return fresh === code ? first : sendNow(fresh, wanted);
};

/** Sends a request from the window. The code is added here, so the window never holds it. */
export const request = async (wanted: ServiceRequest): Promise<ServiceResponse> =>
  (await requestFrom(wanted)).answer;

/** Switches to a service on another computer. It is only kept when the service accepts the code. */
export const connectRemote = async (server: RemoteServer): Promise<Connection> => {
  const previous = remote;
  remote = server;
  const connection = await connect();
  if (connection.kind === "running" || connection.kind === "setup") {
    await saveServer(server);
    return connection;
  }
  remote = previous;
  known = null;
  return connection;
};

export const connectLocal = async (): Promise<Connection> => {
  remote = null;
  await forgetServer();
  return connect();
};

/** What another computer needs to connect to the same service. */
export const accessCode = currentCode;

export const serviceAddress = address;
