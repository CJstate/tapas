"use client";

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { cn } from "@/lib/utils";
import type { ToolUIPart } from "ai";
import { CheckIcon, ClockIcon, XIcon } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import { isValidElement } from "react";
import { CodeBlock } from "./code-block";
import { PANEL_MOTION } from "./motion";
import { Shimmer } from "./shimmer";

/**
 * A work step: one thing pi did, as the Intelligence Hub draws it. While it
 * runs, a brand-tinted card says what is happening, with the call's input on
 * the right; once done, one quiet row with a check and "Show code", which
 * opens the input and the result.
 */
export type ToolProps = ComponentProps<typeof Collapsible>;

export const Tool = ({ className, ...props }: ToolProps) => (
  <Collapsible className={cn("not-prose work-step", className)} {...props} />
);

export type ToolHeaderProps = {
  /** What the step does, in plain words ("Read sales.csv"). */
  title: string;
  /** The tool's own name, shown while it runs ("Running · read"). */
  name: string;
  state: ToolUIPart["state"];
  /** The call's input, shown beside the step while it runs. */
  input?: unknown;
  className?: string;
  /** Drawn in place of the wrench, such as the logo of the service called. */
  icon?: ReactNode;
  /** Drawn after the title, such as whether the call reads or writes. */
  extra?: ReactNode;
};

type Phase = "working" | "done" | "error" | "denied" | "waiting";

const phaseOf = (state: ToolUIPart["state"]): Phase => {
  switch (state) {
    case "input-streaming":
    case "input-available":
      return "working";
    case "output-error":
      return "error";
    case "output-denied":
      return "denied";
    case "approval-requested":
      return "waiting";
    default:
      return "done";
  }
};

const ICONS: Record<Exclude<Phase, "working">, ReactNode> = {
  done: <CheckIcon className="work-step-icon" aria-hidden="true" />,
  error: <XIcon className="work-step-icon error" aria-hidden="true" />,
  denied: <XIcon className="work-step-icon waiting" aria-hidden="true" />,
  waiting: <ClockIcon className="work-step-icon waiting" aria-hidden="true" />,
};

const SR_STATE: Record<Phase, string> = {
  working: "running",
  done: "done",
  error: "failed",
  denied: "blocked",
  waiting: "waiting for you",
};

/** The input as it reads in the preview: a string as it is, anything else as JSON. */
const previewOf = (input: unknown): string =>
  input === undefined ? "" : typeof input === "string" ? input : JSON.stringify(input, null, 2);

export const ToolHeader = ({ className, title, name, state, input, icon, extra }: ToolHeaderProps) => {
  const phase = phaseOf(state);
  return (
    <CollapsibleTrigger className={cn("work-step-head", className)} data-phase={phase}>
      {phase === "working" ? (
        <>
          <span className="work-step-summary">
            <Shimmer as="span" className="work-step-narration" duration={1.5}>
              {title}
            </Shimmer>
            <span className="work-step-caption">Running · {name}</span>
          </span>
          <span className="work-step-code" aria-hidden="true">
            {previewOf(input)}
          </span>
        </>
      ) : (
        <>
          {ICONS[phase]}
          {icon}
          <span className="work-step-title">{title}</span>
          {extra}
          <span className="sr-only">, {SR_STATE[phase]}</span>
          <span className="work-step-toggle" aria-hidden="true">
            <span className="when-closed">{phase === "error" || phase === "denied" ? "Show details" : "Show code"}</span>
            <span className="when-open">Hide</span>
          </span>
        </>
      )}
    </CollapsibleTrigger>
  );
};

export type ToolContentProps = ComponentProps<typeof CollapsibleContent>;

export const ToolContent = ({ className, ...props }: ToolContentProps) => (
  <CollapsibleContent
    className={cn(
      PANEL_MOTION, "work-step-body outline-none",
      className
    )}
    {...props}
  />
);

export type ToolInputProps = ComponentProps<"div"> & {
  input: ToolUIPart["input"];
};

export const ToolInput = ({ className, input, ...props }: ToolInputProps) => (
  <div className={cn("work-step-part", className)} {...props}>
    <h4 className="work-step-label">Input</h4>
    <div>
      <CodeBlock code={JSON.stringify(input, null, 2)} language="json" />
    </div>
  </div>
);

export type ToolOutputProps = ComponentProps<"div"> & {
  output: ToolUIPart["output"];
  errorText: ToolUIPart["errorText"];
};

export const ToolOutput = ({
  className,
  output,
  errorText,
  ...props
}: ToolOutputProps) => {
  if (!(output || errorText)) {
    return null;
  }

  let Output = <div>{output as ReactNode}</div>;

  if (typeof output === "object" && !isValidElement(output)) {
    Output = (
      <CodeBlock code={JSON.stringify(output, null, 2)} language="json" />
    );
  } else if (typeof output === "string") {
    Output = <CodeBlock code={output} language="text" />;
  }

  return (
    <div className={cn("work-step-part", className)} {...props}>
      <h4 className="work-step-label">{errorText ? "Error" : "Result"}</h4>
      <div className={cn("overflow-x-auto text-xs [&_table]:w-full", errorText && "work-step-error")}>
        {errorText && <div>{errorText}</div>}
        {Output}
      </div>
    </div>
  );
};
