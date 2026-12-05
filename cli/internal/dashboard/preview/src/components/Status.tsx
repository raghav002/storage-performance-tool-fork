import { Check, Circle, CircleAlert, LoaderCircle, Square } from "lucide-react";
import type { Run } from "../lib/demo";
export default function Status({ status }: { status: Run["status"] }) {
  const Icon =
    status === "completed"
      ? Check
      : status === "running"
        ? LoaderCircle
        : status === "failed"
          ? CircleAlert
          : Square;
  return (
    <span className={`run-status ${status}`}>
      <Icon size={14} className={status === "running" ? "spinning" : ""} />
      {status === "running"
        ? "Running"
        : status === "completed"
          ? "Completed"
          : status === "failed"
            ? "Failed"
            : "Stopped"}
    </span>
  );
}
export function Dot({ children }: { children: React.ReactNode }) {
  return (
    <span className="inline-label">
      <Circle size={7} fill="currentColor" />
      {children}
    </span>
  );
}
