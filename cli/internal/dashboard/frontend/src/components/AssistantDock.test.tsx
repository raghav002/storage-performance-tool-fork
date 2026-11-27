// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MantineProvider } from "@mantine/core";
import type { ReactNode } from "react";
import {
  afterAll,
  afterEach,
  beforeAll,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import {
  cleanup,
  fireEvent,
  render as renderComponent,
  screen,
  waitFor,
} from "@testing-library/react";
import { apiClient } from "../api/client";
import { queryClient } from "../api/queryClient";
import { faq } from "../help/faq";
import { theme } from "../theme";
import { AssistantDock } from "./AssistantDock";

const originalAdapter = apiClient.defaults.adapter;
const stopRun = faq.find((entry) => entry.id === "stop-run")!;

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

function stubAsk(enabled: boolean) {
  const posts: string[] = [];
  apiClient.defaults.adapter = async (config) => {
    const url = String(config.url ?? "");
    const method = (config.method ?? "get").toLowerCase();
    if (method === "post") posts.push(String(config.data ?? ""));
    if (url.includes("/api/ask") && method === "post") {
      return {
        data: { ok: true, answer: "Recorded IOPS is 90.", provenance: [] },
        status: 200,
        statusText: "",
        headers: { "content-type": "application/json" },
        config,
      };
    }
    if (url.includes("/api/ask")) {
      return {
        data: { enabled, offline: true },
        status: 200,
        statusText: "",
        headers: { "content-type": "application/json" },
        config,
      };
    }
    return {
      data: {},
      status: 404,
      statusText: "",
      headers: {},
      config,
    };
  };
  return posts;
}

async function openDock() {
  render(<AssistantDock />);
  await screen.findByTitle("Help and Ask");
  fireEvent.click(screen.getByRole("button", { name: "Help" }));
}

describe("AssistantDock", () => {
  it("keeps only the Help button when Ask is off", async () => {
    stubAsk(false);
    render(<AssistantDock />);
    expect(await screen.findByRole("button", { name: "Help" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Open Ask" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Help" }));
    expect(screen.getByRole("dialog", { name: "Help" })).toBeTruthy();
    expect(screen.queryByRole("tab", { name: "Ask" })).toBeNull();
    fireEvent.change(screen.getByLabelText("Your question"), {
      target: { value: "how can I cancel the benchmark" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Ask" }));
    expect(screen.getByText("Did you mean?")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: stopRun.question }));
    expect(screen.getByText(stopRun.answer[0])).toBeTruthy();
  });

  it("shares one button and tabs when Ask is on", async () => {
    stubAsk(true);
    render(<AssistantDock />);
    await screen.findByTitle("Help and Ask");
    expect(screen.queryByRole("button", { name: "Open Ask" })).toBeNull();
    expect(screen.getAllByRole("button", { name: "Help" })).toHaveLength(1);
    fireEvent.click(screen.getByRole("button", { name: "Help" }));
    expect(await screen.findByRole("dialog", { name: "Help" })).toBeTruthy();
    fireEvent.click(await screen.findByRole("radio", { name: "Ask" }));
    expect(await screen.findByRole("dialog", { name: "Ask" })).toBeTruthy();
    expect(screen.getByLabelText("Question")).toBeTruthy();
  });

  it("offers Ask about your runs when Help has no match", async () => {
    const posts = stubAsk(true);
    await openDock();
    fireEvent.change(screen.getByLabelText("Your question"), {
      target: { value: "tell me a joke" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Ask" }));
    expect(screen.getByText(/couldn't find a matching question/)).toBeTruthy();
    fireEvent.click(
      screen.getByRole("button", { name: "Ask about your runs" }),
    );
    const input = await screen.findByLabelText("Question");
    expect((input as HTMLInputElement).value).toBe("tell me a joke");
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() =>
      expect(screen.getByText("Recorded IOPS is 90.")).toBeTruthy(),
    );
    expect(posts.some((body) => body.includes("tell me a joke"))).toBe(true);
  });
});
