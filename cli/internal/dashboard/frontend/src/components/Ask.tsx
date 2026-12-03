import {
  Affix,
  Badge,
  Button,
  Paper,
  Table,
  Text,
  TextInput,
} from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { MessageCircle, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import {
  getAskStatus,
  postAsk,
  type AskPoint,
  type AskResponse,
  type AskStatus,
} from "../api/ask";
import { queryKeys } from "../api/queryKeys";

type Turn = { question: string; response: AskResponse };

const examples = [
  "What does p99 latency mean?",
  "Average IOPS across my last 5 runs",
  "Which runs had warnings?",
];

/**
 * Experimental Ask chat, a floating window on every page. It renders nothing
 * unless the server reports Ask as enabled (--ask or DASHBOARD_ASK=1). The
 * server computes every number; a model, when configured, only rewrites the
 * question. The conversation stays mounted while the window is closed.
 */
export function Ask() {
  const status = useQuery({
    queryKey: queryKeys.askStatus,
    queryFn: ({ signal }) => getAskStatus(signal),
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  });
  if (status.data?.enabled !== true) return null;
  return <AskWindow status={status.data} />;
}

function AskWindow({ status }: { status: AskStatus }) {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);
  return (
    <Affix
      position={{
        bottom: "var(--spt-corner-dock-bottom, 1.25rem)",
        right: 20,
      }}
      zIndex={300}
    >
      <Paper
        component="section"
        role="dialog"
        aria-label="Ask"
        shadow="lg"
        withBorder
        className="mb-sm flex max-h-[min(36rem,80vh)] w-[min(26rem,calc(100vw-2.5rem))] flex-col"
        style={{ display: open ? "flex" : "none" }}
      >
        <div className="flex items-center justify-between gap-sm border-b-[0.0625rem] border-divider px-md py-sm">
          <Text component="strong" fw="var(--mantine-font-weight-bold)">
            Ask
          </Text>
          <Badge variant="light" radius="xl">
            {askStatusLabel(status)}
          </Badge>
          <Badge variant="outline" color="yellow" radius="xl">
            Experimental
          </Badge>
        </div>
        <AskPanel />
      </Paper>
      <div className="flex justify-end">
        <Button
          variant="filled"
          radius="xl"
          leftSection={
            open ? (
              <X size="1rem" aria-hidden="true" />
            ) : (
              <MessageCircle size="1rem" aria-hidden="true" />
            )
          }
          aria-label={open ? "Close Ask" : "Open Ask"}
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
        >
          Ask
        </Button>
      </div>
    </Affix>
  );
}

/** Ask conversation without a corner button, for the shared Help dock. */
export function AskPanel({
  initialQuestion = "",
}: {
  initialQuestion?: string;
}) {
  const [question, setQuestion] = useState(initialQuestion);
  const [seededQuestion, setSeededQuestion] = useState(initialQuestion);
  const [pending, setPending] = useState(false);
  const [turns, setTurns] = useState<Turn[]>([]);
  const inputRef = useRef<HTMLInputElement>(null);
  const logRef = useRef<HTMLDivElement>(null);
  const followRef = useRef(true);
  const [unseen, setUnseen] = useState(false);

  // Take a new seed question from the parent while rendering, not in an effect.
  if (initialQuestion !== seededQuestion) {
    setSeededQuestion(initialQuestion);
    if (initialQuestion) setQuestion(initialQuestion);
  }

  // Keep the newest answer in view only when the reader is already at the
  // bottom; otherwise ask() raises the "New response" button.
  useEffect(() => {
    const el = logRef.current;
    if (el && followRef.current) el.scrollTop = el.scrollHeight;
  }, [turns]);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  const ask = async (text: string) => {
    const trimmed = text.trim();
    if (!trimmed || pending) return;
    const history = turns.slice(-4).map((turn) => turn.question);
    setPending(true);
    setQuestion("");
    let response: AskResponse;
    try {
      response = await postAsk(trimmed, history);
    } catch (reason) {
      response = {
        ok: false,
        error: reason instanceof Error ? reason.message : "Could not ask.",
        provenance: [],
      };
    }
    setTurns((current) => [...current, { question: trimmed, response }]);
    if (!followRef.current) setUnseen(true);
    setPending(false);
  };

  return (
    <>
      <div
        ref={logRef}
        className="min-h-40 flex-1 overflow-y-auto px-md py-sm"
        style={{ minHeight: "16rem" }}
        onScroll={() => {
          const el = logRef.current;
          if (!el) return;
          const follow = askShouldFollow(
            el.scrollTop,
            el.scrollHeight,
            el.clientHeight,
          );
          followRef.current = follow;
          if (follow) setUnseen(false);
        }}
      >
        {turns.length === 0 ? (
          <Text size="sm">
            Ask about a metric, a saved run, or the live sample. Numbers come
            from recorded results on this machine.
          </Text>
        ) : (
          turns.map((turn, index) => (
            <TurnView key={`${turn.question}-${index}`} turn={turn} />
          ))
        )}
      </div>
      {unseen && (
        <Button
          size="xs"
          variant="light"
          mx="md"
          onClick={() => {
            const el = logRef.current;
            if (!el) return;
            followRef.current = true;
            el.scrollTop = el.scrollHeight;
            setUnseen(false);
          }}
        >
          New response
        </Button>
      )}
      <div className="flex flex-wrap gap-xs px-md pt-sm">
        {examples.map((example) => (
          <Button
            key={example}
            size="compact-xs"
            variant="default"
            onClick={() => void ask(example)}
            disabled={pending}
          >
            {example}
          </Button>
        ))}
      </div>
      <form
        className="flex items-end gap-xs p-md"
        onSubmit={(event) => {
          event.preventDefault();
          void ask(question);
        }}
      >
        <TextInput
          ref={inputRef}
          className="min-w-0 flex-1"
          aria-label="Question"
          value={question}
          maxLength={2000}
          placeholder="Ask about a run or metric"
          onChange={(event) => setQuestion(event.currentTarget.value)}
          disabled={pending}
        />
        <Button
          type="submit"
          variant="filled"
          disabled={pending || question.trim() === ""}
          loading={pending}
        >
          Send
        </Button>
      </form>
    </>
  );
}

function TurnView({ turn }: { turn: Turn }) {
  const { response } = turn;
  const note = turnNote(response);
  const points = response.provenance ?? [];
  return (
    <article className="mb-md">
      <Text
        size="sm"
        fw="var(--mantine-font-weight-semibold)"
        className="wrap-anywhere"
      >
        {turn.question}
      </Text>
      {response.interpreted_as && (
        <Text size="caption" c="var(--spt-text-muted)">
          Interpreted as: {response.interpreted_as}
        </Text>
      )}
      {response.error ? (
        <Text size="sm" c="red" role="alert">
          {response.error}
        </Text>
      ) : (
        <Text size="sm" className="mt-xs wrap-anywhere">
          {response.answer || response.clarification}
        </Text>
      )}
      {note && (
        <details className="mt-xs">
          <summary className="cursor-pointer text-xs">
            {turnNoteSummary(response)}
          </summary>
          <Text size="caption">{note}</Text>
        </details>
      )}
      {points.length > 0 && (
        <details className="mt-xs">
          <summary className="cursor-pointer text-xs">{`Evidence (${points.length})`}</summary>
          <Table fz="caption" aria-label="Evidence">
            <Table.Thead>
              <Table.Tr>
                <Table.Th scope="col">Run</Table.Th>
                <Table.Th scope="col">Phase</Table.Th>
                <Table.Th scope="col">Metric</Table.Th>
                <Table.Th scope="col">Value</Table.Th>
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {points.map((point, i) => (
                <Table.Tr key={`${point.run_id ?? ""}-${point.metric}-${i}`}>
                  <Table.Td
                    data-label="Run"
                    title={point.run_id || undefined}
                    aria-label={point.run_id || undefined}
                    className="wrap-anywhere"
                  >
                    {shortRunLabel(point.run_id)}
                  </Table.Td>
                  <Table.Td data-label="Phase">{point.phase || "—"}</Table.Td>
                  <Table.Td data-label="Metric">
                    {point.label || point.metric}
                  </Table.Td>
                  <Table.Td
                    data-label="Value"
                    c={point.status === "missing" ? "orange" : undefined}
                  >
                    {formatPoint(point)}
                    {point.detail && (
                      <Text component="small" size="caption" display="block">
                        {point.detail}
                      </Text>
                    )}
                  </Table.Td>
                </Table.Tr>
              ))}
            </Table.Tbody>
          </Table>
        </details>
      )}
    </article>
  );
}

function askProviderTitle(provider?: string): string {
  switch (provider) {
    case "openrouter":
      return "OpenRouter";
    case "nim":
      return "NVIDIA NIM";
    case "openai-compatible":
      return "OpenAI-compatible";
    default:
      return provider || "the model";
  }
}

/** Short status chip. Setup and provider failures stay out of the answer. */
export function askStatusLabel(status: AskStatus | null): string {
  if (!status?.configured || status.offline) return "Local analysis";
  const primary = askProviderTitle(status.provider);
  if (status.fallback_provider)
    return `${primary} · ${askProviderTitle(status.fallback_provider)} ready`;
  return primary;
}

function turnNote(response: AskResponse): string {
  if (response.fallback_used) {
    const used = askProviderTitle(response.provider);
    const from = askProviderTitle(response.fallback_from);
    const extra = response.notice ? ` ${response.notice}` : "";
    return `Used ${used} after ${from} failed.${extra}`;
  }
  return response.notice ?? "";
}

function turnNoteSummary(response: AskResponse): string {
  if (response.fallback_used) return "Provider fallback";
  if (
    /401|403|429|502|provider|API key|SPITFIRE_ASK/i.test(response.notice ?? "")
  )
    return "Provider status";
  return "Note";
}

export function askShouldFollow(
  scrollTop: number,
  scrollHeight: number,
  clientHeight: number,
): boolean {
  return scrollHeight - scrollTop - clientHeight < 48;
}

/** Leaf of a catalog id, shortened so long run folders wrap inside the chat. */
export function shortRunLabel(id?: string): string {
  const value = (id ?? "").trim();
  if (!value) return "—";
  const leaf = value.split("/").filter(Boolean).pop() ?? value;
  if (leaf.length <= 28) return leaf;
  return `${leaf.slice(0, 12)}…${leaf.slice(-10)}`;
}

function formatPoint(point: AskPoint): string {
  if (point.status === "missing") return "Missing";
  if (point.value == null)
    return point.status === "delayed" ? "Delayed" : point.detail || "—";
  if (point.status === "delayed") return `${point.value} (delayed)`;
  return String(point.value);
}
