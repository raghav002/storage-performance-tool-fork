import * as React from "react";
import {
  ActionIcon,
  Button as MantineButton,
  Input as MantineInput,
  NativeSelect as MantineNativeSelect,
  Checkbox as MantineCheckbox,
  Radio as MantineRadio,
  Modal as MantineModal,
  Drawer as MantineDrawer,
} from "@mantine/core";
import { clsx, type ClassValue } from "clsx";
import { ChevronDown } from "lucide-react";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

// Keep application actions independent of the component library's variant names.
export function Button({
  className,
  variant = "default",
  size = "default",
  type = "button",
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "default" | "secondary" | "ghost" | "destructive";
  size?: "default" | "sm" | "icon";
}) {
  const appearance = {
    default: "filled",
    secondary: "default",
    ghost: "subtle",
    destructive: "light",
  } as const;
  const buttonStyles = {
    default:
      "border border-transparent bg-action text-white hover:bg-action-hover",
    secondary: "border border-control bg-raised text-primary hover:bg-hover",
    ghost:
      "border border-transparent bg-transparent text-secondary hover:bg-hover hover:text-primary",
    destructive:
      "border border-danger-border bg-danger-surface text-danger hover:bg-danger-border",
  };
  const common = {
    ...props,
    type,
    variant: appearance[variant],
    color:
      variant === "destructive"
        ? "red"
        : variant === "ghost"
          ? "gray"
          : undefined,
    className: cn(
      "shrink-0 rounded-md text-sm font-medium disabled:opacity-40 [&_svg]:size-3.5",
      buttonStyles[variant],
      size === "icon" ? "size-8 p-0" : size === "sm" ? "h-8 px-3" : "h-10 px-4",
      className,
    ),
  };
  return size === "icon" ? (
    <ActionIcon {...common} size={32} />
  ) : (
    <MantineButton
      {...common}
      size={size === "sm" ? "compact-sm" : "sm"}
      classNames={{ label: "gap-2" }}
    />
  );
}

export function Input({
  className,
  ref,
  size,
  ...props
}: React.ComponentPropsWithRef<"input">) {
  return (
    <MantineInput
      {...props}
      ref={ref}
      inputSize={size?.toString()}
      classNames={{ input: cn("input", className) }}
    />
  );
}

export function NativeSelect({
  compact = false,
  className,
  ref,
  size,
  leftSection,
  ...props
}: React.ComponentPropsWithRef<"select"> & {
  compact?: boolean;
  leftSection?: React.ReactNode;
}) {
  return (
    <MantineNativeSelect
      {...props}
      ref={ref}
      size="sm"
      leftSection={leftSection}
      leftSectionWidth={compact ? 24 : 32}
      leftSectionPointerEvents="none"
      rightSection={<ChevronDown size={14} aria-hidden="true" />}
      rightSectionWidth={compact ? 24 : 32}
      rightSectionPointerEvents="none"
      styles={{
        input: {
          height: compact ? 32 : 40,
          minHeight: compact ? 32 : 40,
          paddingLeft: leftSection ? (compact ? 24 : 32) : 12,
          paddingRight: compact ? 24 : 32,
          paddingTop: 0,
          paddingBottom: 0,
          lineHeight: `${(compact ? 32 : 40) - 2}px`,
          textAlign: "left",
          fontSize: compact ? 13 : 14,
        },
      }}
      classNames={{
        root: cn("min-w-0", compact ? "w-[128px]" : leftSection && "w-[160px]"),
        input: className,
        section: "text-muted",
      }}
    />
  );
}

export function Checkbox({
  ref,
  size,
  type,
  ...props
}: React.ComponentPropsWithRef<"input">) {
  return <MantineCheckbox {...props} ref={ref} size="xs" />;
}

export function Radio({
  ref,
  size,
  type,
  ...props
}: React.ComponentPropsWithRef<"input">) {
  return <MantineRadio {...props} ref={ref} size="xs" />;
}

export function Modal({
  open,
  onOpenChange,
  title,
  description,
  children,
  wide = false,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: string;
  children: React.ReactNode;
  wide?: boolean;
}) {
  const descriptionId = React.useId();
  // NewRun mounts already open and unmounts on close. Mantine's focus return
  // observes open/close transitions, so retain the trigger for this lifecycle.
  const [mountTrigger] = React.useState(() =>
    open && document.activeElement instanceof HTMLElement
      ? document.activeElement
      : null,
  );
  React.useEffect(
    () => () => {
      if (!mountTrigger) return;
      requestAnimationFrame(() => {
        if (
          mountTrigger.isConnected &&
          !document.querySelector('[role="dialog"]')
        ) {
          mountTrigger.focus({ preventScroll: true });
        }
      });
    },
    [mountTrigger],
  );
  return (
    <MantineModal
      opened={open}
      onClose={() => onOpenChange(false)}
      title={title}
      centered
      size={wide ? 700 : 540}
      padding={0}
      aria-describedby={description ? descriptionId : undefined}
      closeButtonProps={{ "aria-label": "Close dialog" }}
      overlayProps={{ backgroundOpacity: 0.22, blur: 2 }}
      transitionProps={{ duration: 120 }}
      classNames={{
        content: "preview-modal",
        header: "dialog-titlebar",
        body: "p-0",
      }}
    >
      {description && (
        <p
          id={descriptionId}
          className="dialog-description pt-3 px-6 pb-0 text-muted text-sm leading-normal"
        >
          {description}
        </p>
      )}
      {children}
    </MantineModal>
  );
}

export function Drawer({
  open,
  onClose,
  title,
  children,
  size = 520,
  closeLabel = "Close details",
  onAfterClose,
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  children: React.ReactNode;
  size?: number;
  closeLabel?: string;
  onAfterClose?: () => void;
}) {
  return (
    <MantineDrawer
      opened={open}
      onClose={onClose}
      onExitTransitionEnd={onAfterClose}
      position="right"
      title={title}
      size={size}
      padding={0}
      overlayProps={{ backgroundOpacity: 0.5 }}
      closeButtonProps={{ "aria-label": closeLabel }}
      transitionProps={{ duration: 140 }}
      classNames={{
        body: "p-5 max-[550px]:p-4",
        header: "border-b border-border bg-panel px-5 py-4",
        content: "border-l border-border bg-panel text-primary",
      }}
      styles={{ title: { fontSize: 18, fontWeight: 600 } }}
    >
      {children}
    </MantineDrawer>
  );
}

export function SectionBar({
  children,
  className,
  ...props
}: React.ComponentProps<"div">) {
  return (
    <div
      {...props}
      className={cn(
        "section-bar flex min-h-[48px] items-center justify-between gap-4 max-[850px]:flex-wrap max-[850px]:py-2",
        "[&_h2]:flex [&_h2]:items-center [&_h2]:gap-2",
        "[&_h2>span]:text-xs [&_h2>span]:font-normal [&_h2>span]:text-muted",
        className,
      )}
    >
      {children}
    </div>
  );
}

export function ReviewList({
  children,
  className,
  ...props
}: React.ComponentProps<"dl">) {
  return (
    <dl
      {...props}
      className={cn(
        "review-list m-0 grid grid-cols-[115px_minmax(0,1fr)] gap-x-5 gap-y-4 text-sm",
        "[&_dt]:text-muted [&_dd]:m-0 [&_dd]:leading-normal [&_dd]:wrap-anywhere",
        "max-[550px]:grid-cols-[80px_minmax(0,1fr)] max-[550px]:gap-3",
        className,
      )}
    >
      {children}
    </dl>
  );
}
