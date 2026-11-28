import {
  ActionIcon,
  Affix,
  Badge,
  CloseButton,
  Group,
  Paper,
  SegmentedControl,
  Text,
} from "@mantine/core";
import { useQuery } from "@tanstack/react-query";
import { CircleHelp } from "lucide-react";
import { useEffect, useState } from "react";
import { getAskStatus } from "../api/ask";
import { queryKeys } from "../api/queryKeys";
import { AskPanel, askStatusLabel } from "./Ask";
import { HelpAssistant } from "./HelpAssistant";

/**
 * One bottom-right dock for Help and, when enabled, Ask. Help is always
 * present. Ask is a second tab only when the server was started with --ask
 * or DASHBOARD_ASK=1, so the two never use overlapping corner buttons.
 */
export function AssistantDock() {
  const status = useQuery({
    queryKey: queryKeys.askStatus,
    queryFn: ({ signal }) => getAskStatus(signal),
    staleTime: Number.POSITIVE_INFINITY,
    retry: false,
  });
  const askStatus = status.data?.enabled === true ? status.data : null;
  const [open, setOpen] = useState(false);
  const [tab, setTab] = useState<"help" | "ask">("help");
  const [askSeed, setAskSeed] = useState("");

  useEffect(() => {
    if (!askStatus && tab === "ask") setTab("help");
  }, [askStatus, tab]);

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  const openAsk = (question = "") => {
    setAskSeed(question);
    setTab("ask");
    setOpen(true);
  };

  if (!askStatus) return <HelpAssistant />;

  return (
    <Affix
      position={{
        bottom: "var(--spt-corner-dock-bottom, 1.25rem)",
        right: 20,
      }}
      zIndex={300}
    >
      <Paper
          withBorder
          shadow="md"
          radius="md"
          role="dialog"
          aria-label={tab === "ask" ? "Ask" : "Help"}
          className="flex max-h-[min(36rem,calc(100vh-var(--spt-corner-dock-bottom,1.25rem)-1rem))] w-[min(26rem,calc(100vw-32px))] flex-col overflow-hidden"
          style={{ display: open ? "flex" : "none" }}
        >
          <Group
            justify="space-between"
            px="md"
            py="xs"
            wrap="nowrap"
            className="border-b border-(--spt-border-divider)"
          >
            <SegmentedControl
              size="xs"
              value={tab}
              onChange={(value) => setTab(value as "help" | "ask")}
              data={[
                { label: "Help", value: "help" },
                { label: "Ask", value: "ask" },
              ]}
              aria-label="Help or Ask"
            />
            {tab === "ask" && (
              <Group gap={6} wrap="nowrap">
                <Badge variant="light" radius="xl">
                  {askStatusLabel(askStatus)}
                </Badge>
                <Badge variant="outline" color="yellow" radius="xl">
                  Experimental
                </Badge>
              </Group>
            )}
            <CloseButton
              aria-label={tab === "ask" ? "Close Ask" : "Close help"}
              onClick={() => setOpen(false)}
            />
          </Group>
          <div
            className="flex min-h-0 flex-1 flex-col"
            hidden={tab !== "help"}
          >
            <HelpAssistant
              embedded
              onAskAboutRuns={(question) => openAsk(question)}
            />
          </div>
          <div
            className="flex min-h-0 flex-1 flex-col"
            hidden={tab !== "ask"}
          >
            <AskPanel status={askStatus} initialQuestion={askSeed} />
          </div>
        </Paper>
      {!open && (
        <ActionIcon
          size={48}
          radius="xl"
          aria-label="Help"
          title="Help and Ask"
          onClick={() => setOpen(true)}
        >
          <CircleHelp size={26} aria-hidden="true" />
        </ActionIcon>
      )}
    </Affix>
  );
}
