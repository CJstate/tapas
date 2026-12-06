"use client";

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { cn } from "@/lib/utils";
import { highlight } from "@/features/chat/highlight";
import type { ToolUIPart } from "ai";
import { ChevronRightIcon } from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import { isValidElement, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { HighlightToken } from "streamdown";
import { CodeBlock } from "./code-block";
import { PANEL_MOTION } from "./motion";
import { Shimmer } from "./shimmer";

/**
 * A work step: one thing pi did, as the Intelligence Hub draws it. One line
 * that says what, in the present while it runs and the past once done. A
 * click opens its detail: what went in and what came out. A step that runs
 * now is not a line but the live box (StepLive), which becomes the line once
 * the step is done.
 */
export type StepProps = ComponentProps<typeof Collapsible>;

export const Step = ({ className, ...props }: StepProps) => (
  <Collapsible className={cn("work-step", className)} {...props} />
);

export type StepHeaderProps = {
  /** What the step does, in plain words ("Read sales.csv"). */
  title: string;
  /** The step runs now: its title shimmers. */
  running?: boolean;
  /** The state as a screen reader hears it after the title ("done"). */
  said: string;
  /** The state as the line shows it, when the title does not say it ("Failed"). */
  shown?: string;
  /** How the shown state is colored. */
  tone?: "error" | "warn" | "quiet";
  className?: string;
  /** Drawn before the title, such as the logo of the service called. */
  icon?: ReactNode;
  /** Drawn after the title, such as whether the call reads or writes. */
  extra?: ReactNode;
};

export const StepHeader = ({ className, title, running = false, said, shown, tone = "quiet", icon, extra }: StepHeaderProps) => (
  <CollapsibleTrigger className={cn("work-step-head", className)} data-running={running || undefined}>
    {icon}
    {running ? (
      <Shimmer as="span" className="work-step-title" duration={1.5}>
        {title}
      </Shimmer>
    ) : (
      <span className="work-step-title">{title}</span>
    )}
    {extra}
    {shown && (
      <span className={cn("work-step-state", tone)} aria-hidden="true">
        {shown}
      </span>
    )}
    <span className="sr-only">, {said}</span>
    <ChevronRightIcon className="work-step-chevron" aria-hidden="true" />
  </CollapsibleTrigger>
);

export type StepContentProps = ComponentProps<typeof CollapsibleContent>;

export const StepContent = ({ className, ...props }: StepContentProps) => (
  <CollapsibleContent className={cn(PANEL_MOTION, "work-step-body outline-none", className)} {...props} />
);

/** How many of the newest lines the live box draws: more than fit, so the box is always full. */
const LIVE_LINES = 24;

export type StepLiveProps = {
  /** What pi is doing, in words ("Writing app.py"). */
  title: string;
  /** The kind of work, under the title ("Writing code"), when it says more than the title. */
  caption?: string;
  /** The state as a screen reader hears it after the title ("running"). */
  said?: string;
  /** What pi writes, as it comes in: its reasoning, a file, a command. */
  text: string;
  /** The language of code; left out for prose, which wraps. */
  language?: string;
  className?: string;
};

/**
 * The live box: the step that runs now, in place of its line. What pi is
 * doing on the left, and what it writes on the right as it comes in. The
 * box keeps its height: the writing fills it from the top, then follows the
 * newest line, fading out at the edge. The writing is drawn for the eye
 * only; a screen reader hears the title and the state.
 */
export const StepLive = ({ title, caption, said, text, language, className }: StepLiveProps) => {
  const stream = useRef<HTMLDivElement>(null);
  const tail = text.split("\n").slice(-LIVE_LINES).join("\n");
  const lines = useLiveTokens(tail, language);

  // Follow the newest line once the writing is taller than the box.
  useLayoutEffect(() => {
    const el = stream.current;
    if (!el) return;
    const over = el.scrollHeight > el.clientHeight + 1 || text.length > tail.length;
    el.scrollTop = el.scrollHeight;
    el.dataset.over = String(over);
  }, [text, tail, lines]);

  return (
    <div className={cn("work-live", className)}>
      <div className="work-live-summary">
        <span className="work-live-title">
          {title}
          {said && <span className="sr-only">, {said}</span>}
        </span>
        {caption && <span className="work-live-caption">{caption}</span>}
      </div>
      <div ref={stream} className={cn("work-live-stream", language ? "code" : "prose")} aria-hidden="true">
        {lines.map((line, i) => (
          <span className="block" key={i}>
            {line.map((t, j) => (
              <span key={j} style={{ color: t.color }}>
                {t.content}
              </span>
            ))}
            {"\n"}
          </span>
        ))}
      </div>
    </div>
  );
};

/**
 * The text's lines, colored as code when it has a language. The colors of
 * the lines before stay on screen while the newest text is colored, so
 * streaming code does not flicker between plain and colored.
 */
function useLiveTokens(text: string, language: string | undefined): HighlightToken[][] {
  const [colored, setColored] = useState<{ text: string; lines: HighlightToken[][] } | null>(null);
  useEffect(() => {
    if (!language || !text) return;
    let current = true;
    void highlight(text, language).then((r) => {
      if (current && r) setColored({ text, lines: r.tokens });
    });
    return () => {
      current = false;
    };
  }, [text, language]);

  const plain = text.split("\n").map((content): HighlightToken[] => [{ content }]);
  if (!language || !colored) return plain;
  if (colored.text === text) return colored.lines;
  // Colored lines that still match the text keep their colors; the rest are plain until colored.
  return plain.map((line, i) => (colored.lines[i]?.map((t) => t.content).join("") === line[0].content ? colored.lines[i] : line));
}

export type ToolInputProps = ComponentProps<"div"> & {
  input: ToolUIPart["input"];
  /** The heading over the input. */
  label?: string;
  /** The input as code in this language, instead of as JSON. */
  code?: { text: string; language: string };
};

export const ToolInput = ({ className, input, label = "Input", code, ...props }: ToolInputProps) => (
  <div className={cn("work-step-part", className)} {...props}>
    <h4 className="work-step-label">{label}</h4>
    <div>
      <CodeBlock code={code?.text ?? JSON.stringify(input, null, 2)} language={code?.language ?? "json"} />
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
        {output ? Output : null}
      </div>
    </div>
  );
};
