// @vitest-environment jsdom
import {
  cleanup,
  fireEvent,
  render as renderComponent,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MantineProvider } from "@mantine/core";
import type { ReactNode } from "react";
import { apiClient } from "../api/client";
import { queryClient } from "../api/queryClient";
import { theme } from "../theme";
import {
  TerminalPanel,
  cornerDockOffset,
  terminalSocketURL,
} from "./TerminalPanel";

const { FakeTerminal, FakeSocket } = vi.hoisted(() => {
  type HoistedHandler = (value?: unknown) => void;
  class FakeTerminal {
    static instances: FakeTerminal[] = [];
    cols = 100;
    rows = 30;
    dataHandlers: HoistedHandler[] = [];
    resizeHandlers: HoistedHandler[] = [];
    written: unknown[] = [];
    disposed = false;
    constructor() {
      FakeTerminal.instances.push(this);
    }
    loadAddon() {}
    open() {}
    write(data: unknown) {
      this.written.push(data);
    }
    onData(callback: HoistedHandler) {
      this.dataHandlers.push(callback);
      return { dispose() {} };
    }
    onResize(callback: HoistedHandler) {
      this.resizeHandlers.push(callback);
      return { dispose() {} };
    }
    focus() {}
    dispose() {
      this.disposed = true;
    }
  }
  class FakeSocket {
    static sockets: FakeSocket[] = [];
    static OPEN = 1;
    static CLOSED = 3;
    static CONNECTING = 0;
    static CLOSING = 2;
    url: string;
    binaryType = "blob";
    readyState = FakeSocket.CONNECTING;
    onopen: ((event: Event) => void) | null = null;
    onmessage: ((event: MessageEvent) => void) | null = null;
    onclose: ((event: CloseEvent) => void) | null = null;
    onerror: ((event: Event) => void) | null = null;
    sent: unknown[] = [];
    closed = 0;
    constructor(url: string) {
      this.url = url;
      FakeSocket.sockets.push(this);
    }
    send(data: unknown) {
      this.sent.push(data);
    }
    close() {
      this.readyState = FakeSocket.CLOSED;
      this.closed += 1;
      this.onclose?.(new CloseEvent("close"));
    }
    open() {
      this.readyState = FakeSocket.OPEN;
      this.onopen?.(new Event("open"));
    }
  }
  return { FakeTerminal, FakeSocket };
});

const originalAdapter = apiClient.defaults.adapter;

beforeEach(() => {
  vi.stubGlobal(
    "matchMedia",
    vi.fn((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  );
  vi.stubGlobal("WebSocket", FakeSocket);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  apiClient.defaults.adapter = originalAdapter;
  FakeTerminal.instances = [];
  FakeSocket.sockets = [];
});

function render(ui: ReactNode) {
  const client = new QueryClient({
    defaultOptions: queryClient.getDefaultOptions(),
  });
  return renderComponent(ui, {
    wrapper: ({ children }) => (
      <MantineProvider
        theme={theme}
        forceColorScheme="light"
        env="test"
        withCssVariables={false}
        withGlobalClasses={false}
      >
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      </MantineProvider>
    ),
  });
}

function stubAccess(body: unknown, status = 200) {
  apiClient.defaults.adapter = async (config) => ({
    data: body,
    status,
    statusText: "",
    headers: { "content-type": "application/json" },
    config,
  });
}

vi.mock("@xterm/xterm", () => ({ Terminal: FakeTerminal }));
vi.mock("@xterm/addon-fit", () => ({
  FitAddon: class {
    fit() {}
  },
}));

describe("TerminalPanel", () => {
  it("renders nothing and opens no socket when the server has the TUI off", async () => {
    stubAccess({ enabled: false, session_limit: 2, active_sessions: 0 });
    const { container } = render(<TerminalPanel />);
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole("button", { name: "Show TUI" })).toBeNull();
    expect(container.textContent).toBe("");
    expect(FakeSocket.sockets).toHaveLength(0);
  });

  it("renders nothing when access cannot be read", async () => {
    stubAccess({ error: "dashboard offline" }, 500);
    render(<TerminalPanel />);
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole("button", { name: "Show TUI" })).toBeNull();
    expect(FakeSocket.sockets).toHaveLength(0);
  });

  it("opens only on request, uses the fixed path, sends bytes, and closes on hide, unload and unmount", async () => {
    stubAccess({ enabled: true, session_limit: 2, active_sessions: 0 });
    const view = render(<TerminalPanel />);
    const show = await screen.findByRole("button", { name: "Show TUI" });
    expect(screen.getByText("Idle")).toBeTruthy();
    expect(screen.getByText("Experimental")).toBeTruthy();
    // Rendering the dock never starts a TUI session.
    expect(FakeSocket.sockets).toHaveLength(0);
    fireEvent.click(show);
    await waitFor(() => expect(FakeSocket.sockets).toHaveLength(1));
    expect(screen.getByText("Connecting")).toBeTruthy();
    const socket = FakeSocket.sockets[0];
    expect(socket.url).toBe("ws://localhost:3000/api/terminal/ws");
    expect(socket.url.includes("?")).toBe(false);
    socket.open();
    expect(await screen.findByText("Connected")).toBeTruthy();
    const term = FakeTerminal.instances[0];
    expect(socket.sent).toContainEqual(
      JSON.stringify({ type: "resize", cols: 100, rows: 30 }),
    );
    term.dataHandlers[0]("/bin/sh -c id");
    const typed = socket.sent.at(-1);
    expect(ArrayBuffer.isView(typed)).toBe(true);
    expect(new TextDecoder().decode(typed as Uint8Array)).toBe("/bin/sh -c id");
    fireEvent(window, new Event("pagehide"));
    expect(socket.closed).toBe(1);
    expect(await screen.findByText("Disconnected")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Hide TUI" }));
    expect(term.disposed).toBe(true);
    view.unmount();
  });

  it("shows process exit and reconnects with a new socket", async () => {
    stubAccess({ enabled: true, session_limit: 2, active_sessions: 1 });
    render(<TerminalPanel />);
    fireEvent.click(await screen.findByRole("button", { name: "Show TUI" }));
    await waitFor(() => expect(FakeSocket.sockets).toHaveLength(1));
    const first = FakeSocket.sockets[0];
    first.open();
    first.onmessage?.(
      new MessageEvent("message", {
        data: JSON.stringify({ type: "exit", code: 0 }),
      }),
    );
    expect(await screen.findByText("The TUI exited with code 0.")).toBeTruthy();
    expect(screen.getByText("Exited")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Reconnect" }));
    await waitFor(() => expect(FakeSocket.sockets).toHaveLength(2));
    expect(FakeSocket.sockets[1].url).toBe(first.url);
    expect(first.closed).toBeGreaterThan(0);
  });

  it("uses wss on https pages", () => {
    expect(
      terminalSocketURL({ protocol: "https:", host: "127.0.0.1:8000" }),
    ).toBe("wss://127.0.0.1:8000/api/terminal/ws");
  });

  it("opens the TUI when a dashboard run is already in progress", async () => {
    stubAccess({
      enabled: true,
      session_limit: 2,
      active_sessions: 0,
      run_id: "mt-dashboard-hold",
    });
    render(<TerminalPanel />);
    expect(
      await screen.findByRole("button", { name: "Hide TUI" }),
    ).toBeTruthy();
    await waitFor(() => expect(FakeSocket.sockets).toHaveLength(1));
    expect(screen.getByText("Attaching to the dashboard run.")).toBeTruthy();
    expect(
      screen.getByRole("region", { name: "Interactive spt TUI" }),
    ).toBeTruthy();
    FakeSocket.sockets[0].open();
    expect(
      await screen.findByText(
        "Showing dashboard run mt-dashboard-hold. This is the same spt TUI as a CLI run.",
      ),
    ).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Show TUI" })).toBeNull();
  });

  it("computes a corner-dock offset from the panel height and margin", () => {
    expect(cornerDockOffset(400, 16)).toBe("432px");
    expect(cornerDockOffset(0, 0, 16)).toBe("16px");
    expect(cornerDockOffset(-8, 0, 16)).toBe("8px");
  });

  it("sets --spt-corner-dock-bottom while the TUI bar is mounted and clears it on unmount", async () => {
    stubAccess({ enabled: true, session_limit: 2, active_sessions: 0 });
    const view = render(<TerminalPanel />);
    await screen.findByRole("button", { name: "Show TUI" });
    expect(
      document.documentElement.style.getPropertyValue(
        "--spt-corner-dock-bottom",
      ),
    ).toMatch(/px$/);
    view.unmount();
    expect(
      document.documentElement.style.getPropertyValue(
        "--spt-corner-dock-bottom",
      ),
    ).toBe("");
  });
});
