import { cn } from "./ui";
import { useEffect, useRef, type ReactNode } from "react";
import { connect, disconnect, init, use, type EChartsType } from "echarts/core";
import { LineChart, type LineSeriesOption } from "echarts/charts";
import {
  DataZoomInsideComponent,
  GridComponent,
  TooltipComponent,
  BrushComponent,
  ToolboxComponent,
} from "echarts/components";
import { CanvasRenderer } from "echarts/renderers";
import { time, number } from "../lib/demo";
import { palette, typography } from "../design";

use([
  LineChart,
  GridComponent,
  TooltipComponent,
  DataZoomInsideComponent,
  BrushComponent,
  ToolboxComponent,
  CanvasRenderer,
]);

// Connected charts share hover and zoom. Release the group after its last plot closes.
const groups = new Map<string, Set<EChartsType>>();
export type Line = { label: string; color: string; values: (number | null)[] };

export default function Chart({
  title,
  unit,
  times,
  lines,
  syncKey,
  onInspect,
  inspectedTime,
  controls,
  onWindowChange,
  height = 132,
}: {
  title: string;
  unit: string;
  times: number[];
  lines: Line[];
  syncKey: string;
  onInspect: (time: number | null) => void;
  inspectedTime: number | null;
  controls?: ReactNode;
  onWindowChange?: (range: [number, number]) => void;
  height?: number;
}) {
  const container = useRef<HTMLDivElement>(null);
  const plot = useRef<EChartsType | null>(null);
  const callback = useRef(onInspect);
  callback.current = onInspect;
  const windowCallback = useRef(onWindowChange);
  windowCallback.current = onWindowChange;
  const timeValues = useRef(times);
  timeValues.current = times;

  useEffect(() => {
    if (!container.current) return;
    const chart = init(container.current, undefined, {
      renderer: "canvas",
      height,
    });
    plot.current = chart;
    chart.setOption({
      animation: false,
      backgroundColor: "transparent",
      textStyle: { fontFamily: typography.sans, fontSize: typography.caption },
      grid: { left: 60, right: 24, top: 14, bottom: 30 },
      xAxis: {
        type: "value",
        min: "dataMin",
        max: "dataMax",
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { show: false },
        axisLabel: { color: palette.muted, formatter: time, hideOverlap: true },
        axisPointer: {
          label: {
            formatter: (params: { value: number }) => time(params.value),
          },
        },
      },
      yAxis: {
        type: "value",
        min: 0,
        splitNumber: 3,
        axisLine: { show: false },
        axisTick: { show: false },
        splitLine: { lineStyle: { color: palette.border } },
        axisLabel: {
          color: palette.muted,
          formatter: (value: number) =>
            value >= 1000
              ? `${(value / 1000).toFixed(value % 1000 ? 1 : 0)}k`
              : value.toFixed(value < 10 && value !== 0 ? 1 : 0),
        },
      },
      tooltip: {
        trigger: "axis",
        renderMode: "richText",
        backgroundColor: palette.raised,
        borderColor: palette.control,
        textStyle: { color: palette.text, fontSize: typography.caption },
        confine: true,
        valueFormatter: (value: unknown) => {
          const amount = Array.isArray(value) ? value[1] : value;
          return amount == null ? "—" : `${number(Number(amount), 2)} ${unit}`;
        },
        axisPointer: {
          type: "line",
          snap: true,
          lineStyle: { color: `${palette.muted}80` },
        },
      },
      dataZoom: [
        {
          type: "inside",
          xAxisIndex: 0,
          filterMode: "none",
          zoomOnMouseWheel: false,
          moveOnMouseMove: false,
        },
      ],
      toolbox: { show: false },
      brush: {
        xAxisIndex: 0,
        brushType: "lineX",
        brushMode: "single",
        transformable: false,
        brushStyle: {
          color: `${palette.accent}26`,
          borderColor: `${palette.accent}80`,
        },
      },
      series: [],
    });
    // Enable rectangle selection immediately, matching the preview's drag-to-zoom control.
    chart.dispatchAction({
      type: "takeGlobalCursor",
      key: "brush",
      brushOption: { brushType: "lineX", brushMode: "single" },
    });
    chart.on("brushEnd", (event: unknown) => {
      const range = (event as { areas?: { coordRange?: number[] }[] })
        .areas?.[0]?.coordRange;
      if (range?.length === 2 && range.every(Number.isFinite)) {
        chart.dispatchAction({
          type: "dataZoom",
          startValue: range[0],
          endValue: range[1],
        });
      }
      chart.dispatchAction({ type: "brush", areas: [] });
    });
    chart.on("datazoom", () => {
      if (!windowCallback.current || !timeValues.current.length) return;
      const zoom = (
        chart.getOption().dataZoom as {
          start?: number;
          end?: number;
          startValue?: number;
          endValue?: number;
        }[]
      )[0];
      const first = timeValues.current[0];
      const last = timeValues.current[timeValues.current.length - 1];
      windowCallback.current([
        typeof zoom.startValue === "number"
          ? zoom.startValue
          : first + ((last - first) * (zoom.start ?? 0)) / 100,
        typeof zoom.endValue === "number"
          ? zoom.endValue
          : first + ((last - first) * (zoom.end ?? 100)) / 100,
      ]);
    });
    chart.group = syncKey;
    const members = groups.get(syncKey) ?? new Set<EChartsType>();
    members.add(chart);
    groups.set(syncKey, members);
    connect(syncKey);
    chart.on("updateAxisPointer", (event: unknown) => {
      const info = event as { axesInfo?: { axisDim: string; value: number }[] };
      const x = info.axesInfo?.find((axis) => axis.axisDim === "x")?.value;
      if (typeof x === "number" && Number.isFinite(x)) callback.current(x);
    });
    chart.getZr().on("globalout", () => callback.current(null));
    const observer = new ResizeObserver(() => {
      if (container.current && container.current.clientWidth > 0)
        chart.resize();
    });
    observer.observe(container.current);
    return () => {
      observer.disconnect();
      members.delete(chart);
      if (!members.size) {
        disconnect(syncKey);
        groups.delete(syncKey);
      }
      chart.dispose();
      plot.current = null;
    };
  }, [syncKey, height]);

  useEffect(() => {
    const series: LineSeriesOption[] = lines.map((line) => ({
      id: line.label,
      name: line.label,
      type: "line",
      data: times.map((t, index) => [t, line.values[index] ?? null]),
      connectNulls: false,
      showSymbol: false,
      lineStyle: { color: line.color, width: 1.4 },
      itemStyle: { color: line.color },
      emphasis: { disabled: true },
      animation: false,
    }));
    // Do not replace dataZoom: live samples must preserve the user's selected window.
    plot.current?.setOption({ series }, { replaceMerge: ["series"] });
  }, [times, lines, syncKey]);

  useEffect(() => {
    const chart = plot.current;
    if (!chart) return;
    if (inspectedTime === null) {
      chart.dispatchAction({ type: "hideTip" }, { silent: true });
      chart.dispatchAction(
        { type: "updateAxisPointer", currTrigger: "leave" },
        { silent: true },
      );
      return;
    }
    const dataIndex = times.indexOf(inspectedTime);
    if (dataIndex < 0) return;
    // The inspector changes the cursor only. It must never pan or reset dataZoom.
    chart.dispatchAction(
      { type: "showTip", seriesIndex: 0, dataIndex },
      { silent: true },
    );
  }, [inspectedTime, times, syncKey]);

  return (
    <section
      className="chart-track relative bg-plot border-b border-b-border last:border-b-0"
      aria-label={`${title}, ${unit}. Numerical values available in the client table and inspector.`}
    >
      <div
        className={cn(
          "chart-header flex flex-wrap items-center justify-between pt-2 px-4 pb-0 gap-3",
          "[&_>_span]:text-sm [&_>_span]:font-medium",
          "[&_small]:ml-2 [&_small]:text-muted [&_small]:font-normal [&_small]:text-xs",
          "max-[1100px]:[&_small]:hidden",
          "max-[550px]:flex-wrap max-[550px]:gap-2",
        )}
      >
        <span>
          {title}
          <small>{unit}</small>
        </span>
        {controls}
        <div
          className={cn(
            "chart-legend flex gap-4 flex-wrap",
            "[&_>_span]:flex [&_>_span]:gap-1 [&_>_span]:items-center [&_>_span]:text-xs [&_>_span]:text-secondary",
            "[&_i]:w-[12px] [&_i]:h-[2px]",
            "max-[550px]:gap-3",
            "max-[550px]:[&_>_span]:text-xs",
          )}
        >
          {lines.map((line) => (
            <span key={line.label}>
              <i style={{ background: line.color }} />
              {line.label}
            </span>
          ))}
        </div>
      </div>
      <div
        ref={container}
        className="chart-canvas w-full"
        style={{ minHeight: height }}
      />
      {!lines.some((line) => line.values.some((v) => v !== null)) && (
        <div className="chart-empty absolute inset-[40px_0_0] grid place-items-center text-muted text-sm pointer-events-none">
          {times.length
            ? "Unavailable for this phase"
            : "No interval measurements for this phase"}
        </div>
      )}
    </section>
  );
}
