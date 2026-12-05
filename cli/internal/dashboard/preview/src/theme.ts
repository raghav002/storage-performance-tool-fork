import { createTheme, Button, Input, Modal, Table } from "@mantine/core";
import { palette, typography } from "./design";
export const theme = createTheme({
  primaryColor: "blue",
  primaryShade: 7,
  defaultRadius: 8,
  fontFamily: typography.sans,
  fontSizes: { xs: "13px", sm: "14px", md: "15px", lg: "18px", xl: "24px" },
  headings: { fontWeight: "650" },
  respectReducedMotion: true,
  components: {
    Button: Button.extend({ defaultProps: { size: "sm" } }),
    Input: Input.extend({
      defaultProps: { size: "sm" },
      classNames: { input: "border-control bg-input text-primary" },
    }),
    Modal: Modal.extend({
      styles: {
        content: {
          background: palette.panel,
          color: palette.text,
          borderRadius: 14,
          border: `1px solid ${palette.border}`,
          boxShadow: "0 24px 80px #20355226",
        },
        header: {
          background: palette.panel,
          borderBottom: `1px solid ${palette.border}`,
          padding: "20px 24px",
        },
        title: { fontSize: 20, fontWeight: 650 },
      },
    }),
    Table: Table.extend({
      defaultProps: { highlightOnHover: true, withRowBorders: false },
      classNames: {
        table: "w-full border-collapse text-left text-sm",
        th: "bg-raised text-secondary text-xs font-medium px-4 py-3 border-b border-border whitespace-nowrap",
        td: "px-4 py-4 border-b border-border",
        tr: "hover:bg-hover",
      },
    }),
  },
});
