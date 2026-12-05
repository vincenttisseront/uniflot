import OpenAI from "openai";
import type { ClientOptions } from "openai";
import { filterUniflotHeaders } from "./headers.js";

export type UniflotHeaders = Record<string, string>;

export type UniflotOptions = Omit<ClientOptions, "baseURL" | "apiKey" | "maxRetries"> & {
  /** Gateway origin or …/v1 — `/v1` is appended when missing. */
  baseURL?: string;
  apiKey?: string;
  maxRetries?: number;
};

const DEFAULT_MAX_RETRIES = 3;

function normalizeBaseURL(baseURL: string): string {
  const url = baseURL.replace(/\/+$/, "");
  return url.endsWith("/v1") ? url : `${url}/v1`;
}

function resolveBaseURL(explicit?: string): string {
  const fromEnv =
    explicit || process.env.UNIFLOT_BASE_URL || process.env.OPENAI_BASE_URL;
  if (!fromEnv) {
    throw new Error("baseURL or UNIFLOT_BASE_URL / OPENAI_BASE_URL is required");
  }
  return normalizeBaseURL(fromEnv);
}

function resolveApiKey(explicit?: string): string {
  const key =
    explicit || process.env.UNIFLOT_API_KEY || process.env.OPENAI_API_KEY;
  if (!key) {
    throw new Error("apiKey or UNIFLOT_API_KEY / OPENAI_API_KEY is required");
  }
  return key;
}

type CaptureBag = { headers: UniflotHeaders };

/**
 * OpenAI SDK drop-in pointed at a Uniflot gateway.
 *
 * Captures `X-Uniflot-*` response headers on `lastHeaders` after each request.
 */
export class Uniflot extends OpenAI {
  private readonly _capture: CaptureBag;

  constructor(opts: UniflotOptions = {}) {
    const capture: CaptureBag = { headers: {} };
    const userFetch = opts.fetch as
      | ((url: RequestInfo, init?: RequestInit) => Promise<Response>)
      | undefined;

    const fetchWithCapture = async (url: RequestInfo, init?: RequestInit): Promise<Response> => {
      const runner = userFetch ?? globalThis.fetch.bind(globalThis);
      const res = await runner(url as never, init as never);
      capture.headers = filterUniflotHeaders(res.headers as Headers);
      return res as Response;
    };

    super({
      ...opts,
      baseURL: resolveBaseURL(opts.baseURL),
      apiKey: resolveApiKey(opts.apiKey),
      maxRetries: opts.maxRetries ?? DEFAULT_MAX_RETRIES,
      fetch: fetchWithCapture as unknown as ClientOptions["fetch"],
      defaultHeaders: {
        "User-Agent": "uniflot-typescript/0.16.0",
        ...(opts.defaultHeaders as Record<string, string> | undefined),
      },
    });

    this._capture = capture;
  }

  static fromEnv(opts: UniflotOptions = {}): Uniflot {
    return new Uniflot(opts);
  }

  /** `X-Uniflot-*` headers from the most recent HTTP response. */
  get lastHeaders(): UniflotHeaders {
    return { ...this._capture.headers };
  }

  /** Lookup one Uniflot header (case-insensitive; prefix optional). */
  uniflotHeader(name: string, fallback?: string): string | undefined {
    let want = name.toLowerCase();
    if (!want.startsWith("x-uniflot-")) {
      want = `x-uniflot-${want.replace(/^-+/, "")}`;
    }
    for (const [key, value] of Object.entries(this._capture.headers)) {
      if (key.toLowerCase() === want) return value;
    }
    return fallback;
  }
}
