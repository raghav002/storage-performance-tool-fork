// @vitest-environment jsdom
import {
  afterAll,
  afterEach,
  beforeAll,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MantineProvider } from "@mantine/core";
import type { ReactNode } from "react";
import {
  cleanup,
  fireEvent,
  render as renderComponent,
  screen,
} from "@testing-library/react";
import { apiClient } from "../api/client";
import { queryClient } from "../api/queryClient";
import { theme } from "../theme";
import { Ask, askShouldFollow, askStatusLabel, shortRunLabel } from "./Ask";

const originalAdapter = apiClient.defaults.adapter;

beforeAll(() => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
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
});
afterAll(() => vi.unstubAllGlobals());
afterEach(() => {
  cleanup();
  apiClient.defaults.adapter = originalAdapter;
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

function stub(
  status: Record<string, unknown>,
  answer: Record<string, unknown>,
) {
  const bodies: string[] = [];
  apiClient.defaults.adapter = async (config) => {
    if (config.method?.toLowerCase() === "post")
      bodies.push(String(config.data ?? ""));
    return {
      data: config.method?.toLowerCase() === "post" ? answer : status,
      status: 200,
      statusText: "",
      headers: { "content-type": "application/json" },
      config,
    };
  };
  return bodies;
}

const full =
  "mt-dashboard-20261030T222341-3c9623c9/dashboard-20261030.222341.182";
const sample = {
  ok: true,
  mode: "offline",
  answer: "Average IOPS on CREATE is 90 (1 recorded, 1 missing).",
  interpreted_as: "average write iops across the last 5 runs",
  provenance: [
    {
      run_id: full,
      phase: "CREATE",
      metric: "iops",
      label: "IOPS",
      value: 90,
      status: "present",
    },
    {
      run_id: "partial",
      phase: "CREATE",
      metric: "iops",
      label: "IOPS",
      value: null,
      status: "missing",
      detail: "Phase not recorded on this run.",
    },
  ],
};

describe("Ask", () => {
  it("renders nothing when the server has Ask off", async () => {
    stub({ enabled: false, notice: "Ask is off." }, sample);
    const { container } = render(<Ask />);
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.queryByRole("button", { name: "Open Ask" })).toBeNull();
    expect(container.textContent).toBe("");
  });

  it("opens, answers with evidence, keeps the conversation, and closes on Escape", async () => {
    const bodies = stub(
      { enabled: true, configured: false, offline: true },
      sample,
    );
    render(<Ask />);
    const launcher = await screen.findByRole("button", { name: "Open Ask" });
    expect(launcher.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(launcher);
    expect(await screen.findByRole("dialog", { name: "Ask" })).toBeTruthy();
    expect(screen.getByText("Local analysis")).toBeTruthy();
    expect(screen.getByText("Experimental")).toBeTruthy();
    fireEvent.click(
      screen.getByRole("button", {
        name: "Average IOPS across my last 5 runs",
      }),
    );
    expect(
      await screen.findByText(/Average IOPS on CREATE is 90/),
    ).toBeTruthy();
    expect(screen.getByText("Evidence (2)")).toBeTruthy();
    expect(screen.getByText("Missing")).toBeTruthy();
    expect(screen.getByText(/Interpreted as:/)).toBeTruthy();
    expect(screen.getByLabelText(full).textContent).toBe(shortRunLabel(full));
    expect(bodies[0]).toContain("Average IOPS across my last 5 runs");
    expect(bodies[0]).not.toMatch(/api[_-]?key/i);
    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Open Ask" }));
    expect(screen.getByText(/Average IOPS on CREATE is 90/)).toBeTruthy();
  });

  it("names the fallback provider in a collapsed note", async () => {
    stub(
      {
        enabled: true,
        configured: true,
        provider: "nim",
        fallback_provider: "openrouter",
      },
      {
        ok: true,
        provider: "openrouter",
        fallback_used: true,
        fallback_from: "nim",
        answer: "p99 is the 99th percentile.",
        notice: "NVIDIA NIM returned HTTP 401. The key is not shown.",
        provenance: [],
      },
    );
    render(<Ask />);
    fireEvent.click(await screen.findByRole("button", { name: "Open Ask" }));
    expect(screen.getByText("NVIDIA NIM · OpenRouter ready")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Question"), {
      target: { value: "what is p99?" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(await screen.findByText("p99 is the 99th percentile.")).toBeTruthy();
    expect(screen.getByText("Provider fallback")).toBeTruthy();
    expect(
      screen.getByText(/Used OpenRouter after NVIDIA NIM failed/),
    ).toBeTruthy();
  });

  it("formats labels and scroll following", () => {
    expect(askStatusLabel({ configured: false, offline: true })).toBe(
      "Local analysis",
    );
    expect(askShouldFollow(900, 1000, 80)).toBe(true);
    expect(askShouldFollow(100, 1000, 80)).toBe(false);
    expect(shortRunLabel("cli-baseline/base")).toBe("base");
    expect(shortRunLabel("")).toBe("—");
    expect(shortRunLabel("group/dashboard-20261030.222341.182")).toBe(
      "dashboard-20…222341.182",
    );
  });
});
