// Semantic colors shared by the interface and canvas charts.
export const palette = {
  canvas: "#f6f8fb",
  panel: "#ffffff",
  plot: "#ffffff",
  raised: "#f2f5f9",
  input: "#ffffff",
  hover: "#edf3fc",
  selected: "#eaf2ff",
  border: "#dfe5ee",
  control: "#bcc8d8",
  text: "#192b43",
  secondary: "#465b73",
  muted: "#5e7086",
  accent: "#2264d1",
  action: "#2264d1",
  actionHover: "#184fac",
  success: "#147653",
  warning: "#925d09",
  danger: "#bf3446",
  successSurface: "#edf8f2",
  successBorder: "#b9dec9",
  warningSurface: "#fff8e8",
  warningBorder: "#edd59b",
  dangerSurface: "#fff0f1",
  dangerBorder: "#f1bec5",
} as const;
export const typography = {
  sans: 'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',
  caption: 13,
  body: 14,
  section: 16,
  subtitle: 20,
  title: 28,
  metric: 30,
} as const;
export const chartColors = {
  clients: ["#2264d1", "#167d76", "#8a57ca", "#b46a0d", "#bf3446", "#456a93"],
  percentiles: {
    p50: "#167d76",
    p90: "#2264d1",
    p99: "#8a57ca",
    p999: "#b46a0d",
  },
  error: palette.danger,
} as const;
export const designVariables = Object.fromEntries([
  ...Object.entries(palette).map(([name, value]) => [
    `--ui-${name.replace(/[A-Z]/g, (l) => `-${l.toLowerCase()}`)}`,
    value,
  ]),
  ...Object.entries(typography)
    .filter(([, v]) => typeof v === "number")
    .map(([name, value]) => [`--ui-font-${name}`, `${value}px`]),
]);
