import { Badge, Button, Paper, Text } from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useEffect, useRef, useState } from "react";
import { request } from "../api/client";
import { queryKeys } from "../api/queryKeys";

type TerminalInfo = {
  enabled: boolean;
  session_limit: number;
  active_sessions: number;
  run_id?: string;
};

export type TerminalPhase =
  "idle" | "connecting" | "live" | "exited" | "disconnected" | "failed";

const getTerminalInfo = (signal?: AbortSignal) =>
  request<TerminalInfo>(
    { url: "/api/terminal", signal },
    "Could not read TUI access.",
  );

export function terminalSocketURL(
  locationLike: Pick<Location, "protocol" | "host"> = window.location,
): string {
  const proto = locationLike.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${locationLike.host}/api/terminal/ws`;
}

function readControl(
  data: string,
): { type?: string; error?: string; code?: number } | null {
  try {
    const value: unknown = JSON.parse(data);
    if (!value || typeof value !== "object") return null;
    return value as { type?: string; error?: string; code?: number };
  } catch {
    return null;
  }
}

const phaseBadge: Record<TerminalPhase, { label: string; color: string }> = {
  idle: { label: "Idle", color: "gray" },
  connecting: { label: "Connecting", color: "blue" },
  live: { label: "Connected", color: "teal" },
  exited: { label: "Exited", color: "gray" },
  disconnected: { label: "Disconnected", color: "yellow" },
  failed: { label: "Error", color: "red" },
};

/** Offset used by the Help/Ask dock so it sits above this sticky TUI bar. */
export function cornerDockOffset(
  height: number,
  marginBottom = 0,
  gap = 16,
): string {
  return `${Math.max(0, Math.ceil(height + marginBottom + gap))}px`;
}

/**
 * Experimental, opt-in panel that shows the real spt TUI from the dashboard
 * host. It renders nothing unless the server was started with --terminal or
 * DASHBOARD_TERMINAL=1. Opening the dashboard or the panel never starts a
 * benchmark. If a dashboard run is in progress, Show TUI attaches to that
 * run; hiding the panel leaves the run running. With no run, Show TUI starts
 * a standalone spt TUI, and hiding the panel stops that standalone process.
 * While a dashboard run is in progress the panel opens on its own so the live
 * metrics TUI is visible without an extra click.
 */
export function TerminalPanel() {
  const info = useQuery({
    queryKey: queryKeys.terminal,
    queryFn: ({ signal }) => getTerminalInfo(signal),
    staleTime: 0,
    refetchInterval: (query) =>
      query.state.data?.enabled === true ? 2_000 : false,
    retry: false,
  });
  if (info.data?.enabled !== true) return null;
  return (
    <TerminalDock
      limit={info.data.session_limit}
      runID={info.data.run_id ?? ""}
    />
  );
}

function TerminalDock({ limit, runID }: { limit: number; runID: string }) {
  const [open, setOpen] = useState(false);
  const [session, setSession] = useState(0);
  const [phase, setPhase] = useState<TerminalPhase>("idle");
  const [detail, setDetail] = useState("");
  const rootRef = useRef<HTMLDivElement>(null);
  const screenRef = useRef<HTMLDivElement>(null);
  const [seenRun, setSeenRun] = useState(runID);

  useEffect(() => {
    const apply = () => {
      const el = rootRef.current;
      if (!el) return;
      const height = el.getBoundingClientRect().height;
      const marginBottom =
        Number.parseFloat(getComputedStyle(el).marginBottom) || 0;
      document.documentElement.style.setProperty(
        "--spt-corner-dock-bottom",
        cornerDockOffset(height, marginBottom),
      );
    };
    apply();
    const observer =
      typeof ResizeObserver === "function"
        ? new ResizeObserver(apply)
        : undefined;
    if (rootRef.current && observer) observer.observe(rootRef.current);
    window.addEventListener("resize", apply);
    return () => {
      observer?.disconnect();
      window.removeEventListener("resize", apply);
      document.documentElement.style.removeProperty("--spt-corner-dock-bottom");
    };
  }, [open, detail, runID]);

  // React to a dashboard run starting or changing while rendering, not in an
  // effect, so the state updates do not cascade through an extra render.
  if (runID && (!open || runID !== seenRun)) {
    if (!open) {
      setOpen(true);
    } else {
      setSession((value) => value + 1);
    }
    setPhase("connecting");
    setDetail("");
  }
  if (runID !== seenRun) setSeenRun(runID);

  useEffect(() => {
    if (!open || !screenRef.current) return;
    const screen = screenRef.current;
    const socket = new WebSocket(terminalSocketURL());
    socket.binaryType = "arraybuffer";
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
      fontSize: 13,
      theme: {
        background: "#0e1520",
        foreground: "#d7e2f0",
        cursor: "#8eb6ef",
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(screen);
    const sendResize = () => {
      if (socket.readyState !== WebSocket.OPEN) return;
      socket.send(
        JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }),
      );
    };
    socket.onopen = () => {
      setPhase("live");
      fit.fit();
      sendResize();
      term.focus();
    };
    socket.onmessage = (event) => {
      if (typeof event.data === "string") {
        const message = readControl(event.data);
        if (message?.type === "exit") {
          setPhase("exited");
          setDetail(
            typeof message.code === "number"
              ? `The TUI exited with code ${message.code}.`
              : "The TUI exited.",
          );
        } else if (message?.type === "error" && message.error) {
          setDetail(message.error);
        }
        return;
      }
      term.write(
        event.data instanceof ArrayBuffer
          ? new Uint8Array(event.data)
          : event.data,
      );
    };
    socket.onerror = () => setPhase("failed");
    socket.onclose = () =>
      setPhase((current) =>
        current === "exited" || current === "failed" ? current : "disconnected",
      );
    const data = term.onData((input) => {
      if (socket.readyState === WebSocket.OPEN)
        socket.send(new TextEncoder().encode(input));
    });
    const resize = term.onResize(() => sendResize());
    const onPageHide = () => socket.close();
    window.addEventListener("pagehide", onPageHide);
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver === "function") {
      observer = new ResizeObserver(() => fit.fit());
      observer.observe(screen);
    }
    return () => {
      window.removeEventListener("pagehide", onPageHide);
      observer?.disconnect();
      data.dispose();
      resize.dispose();
      socket.close();
      term.dispose();
    };
  }, [open, session]);

  const start = () => {
    setPhase("connecting");
    setDetail("");
  };
  const shown: TerminalPhase = open ? phase : "idle";
  const status =
    shown === "live"
      ? runID
        ? `Showing dashboard run ${runID}. This is the same spt TUI as a CLI run.`
        : "Standalone spt TUI. Start a run from the dashboard to attach this panel to that run."
      : shown === "connecting"
        ? runID
          ? "Attaching to the dashboard run."
          : "Starting the spt TUI."
        : shown === "exited" || shown === "disconnected" || shown === "failed"
          ? detail ||
            "The TUI connection closed. Reconnect starts a new session."
          : runID
            ? `A dashboard run is in progress (${runID}). Show TUI attaches to that run. Hiding the panel leaves the run running.`
            : `Opens a standalone spt TUI when no dashboard run is in progress. Up to ${limit} sessions. Opening it never starts a benchmark.`;

  return (
    <Paper
      ref={rootRef}
      component="section"
      aria-label="SPT TUI"
      withBorder
      shadow="sm"
      className="sticky bottom-0 z-[5] mx-xxl mb-md max-[47.5rem]:mx-md"
    >
      <div className="flex items-center justify-between gap-md px-md py-sm max-[47.5rem]:flex-col max-[47.5rem]:items-start">
        <div className="min-w-0">
          <div className="flex items-center gap-xs">
            <Text
              component="strong"
              size="xs"
              fw="var(--mantine-font-weight-bold)"
            >
              TUI
            </Text>
            <Badge size="sm" variant="light" color={phaseBadge[shown].color}>
              {phaseBadge[shown].label}
            </Badge>
            <Badge size="sm" variant="outline" color="yellow">
              Experimental
            </Badge>
          </div>
          <Text size="caption" className="mt-xxs wrap-anywhere" role="status">
            {status}
          </Text>
        </div>
        <div className="flex shrink-0 gap-xs">
          {open &&
            (phase === "exited" ||
              phase === "disconnected" ||
              phase === "failed") && (
              <Button
                size="xs"
                onClick={() => {
                  start();
                  setSession((value) => value + 1);
                }}
              >
                Reconnect
              </Button>
            )}
          <Button
            size="xs"
            variant={open ? "default" : "filled"}
            aria-expanded={open}
            aria-controls="spt-tui-panel"
            onClick={() => {
              if (!open) start();
              setOpen((value) => !value);
            }}
          >
            {open ? "Hide TUI" : "Show TUI"}
          </Button>
        </div>
      </div>
      {open && (
        <div
          id="spt-tui-panel"
          className="border-t-[0.0625rem] border-divider p-sm"
        >
          <div
            ref={screenRef}
            role="region"
            aria-label="Interactive spt TUI"
            className="h-[32rem] overflow-hidden rounded-md bg-[#0e1520] max-[47.5rem]:h-[22rem] [&_.xterm]:h-full"
          />
        </div>
      )}
    </Paper>
  );
}
