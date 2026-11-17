import { request } from "./client";

export type AskPoint = {
  run_id?: string;
  phase?: string;
  metric: string;
  label?: string;
  value: number | null;
  status: string;
  source?: string;
  detail?: string;
};
export type AskResponse = {
  ok: boolean;
  mode?: string;
  provider?: string;
  model?: string;
  answer?: string;
  clarification?: string;
  notice?: string;
  error?: string;
  window?: string;
  interpreted_as?: string;
  fallback_used?: boolean;
  fallback_from?: string;
  provenance?: AskPoint[];
};
export type AskStatus = {
  /** False unless the dashboard was started with --ask or DASHBOARD_ASK=1. */
  enabled?: boolean;
  configured?: boolean;
  provider?: string;
  model?: string;
  fallback_provider?: string;
  fallback_model?: string;
  offline?: boolean;
  notice?: string;
};

export const getAskStatus = (signal?: AbortSignal) =>
  request<AskStatus>(
    { url: "/api/ask", signal, headers: { "Cache-Control": "no-store" } },
    "Could not read Ask status.",
  );

/** The browser sends only the question and recent questions, never a key. */
export const postAsk = (question: string, history: string[]) =>
  request<AskResponse>(
    { url: "/api/ask", method: "POST", data: { question, history } },
    "Ask failed.",
  );
