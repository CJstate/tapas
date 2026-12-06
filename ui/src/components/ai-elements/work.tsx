"use client";

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { cn } from "@/lib/utils";
import { HubMark } from "@/components/HubMark";
import { ChevronRightIcon } from "lucide-react";
import type { ComponentProps } from "react";
import { PANEL_MOTION } from "./motion";
import { Shimmer } from "./shimmer";

/**
 * The work behind a reply, as the Intelligence Hub draws it: one header
 * over all of the reply's steps. While the reply is written the header says
 * so and the steps show under it; once done it is one quiet line that says
 * what was done, and a click shows the steps again.
 */
export type WorkProps = ComponentProps<typeof Collapsible>;

export const Work = ({ className, ...props }: WorkProps) => (
  <Collapsible className={cn("not-prose work", className)} {...props} />
);

export type WorkHeaderProps = {
  /** The reply is still being written. */
  working: boolean;
  /** The header's words while working ("Working…"). */
  workingText: string;
  /** What the steps did, once the reply is done. */
  summary: string;
  className?: string;
};

export const WorkHeader = ({ working, workingText, summary, className }: WorkHeaderProps) => (
  <CollapsibleTrigger className={cn("work-head", className)}>
    {/* The Hub mark spins while pi works, then closes its ring when the reply is done. */}
    <HubMark className="hub-mark work-mark" state={working ? "thinking" : "done"} />
    {working ? (
      <Shimmer as="span" duration={1}>
        {workingText}
      </Shimmer>
    ) : (
      <span>{summary}</span>
    )}
    <ChevronRightIcon className="work-chevron" aria-hidden="true" />
  </CollapsibleTrigger>
);

export type WorkContentProps = ComponentProps<typeof CollapsibleContent>;

export const WorkContent = ({ className, children, ...props }: WorkContentProps) => (
  <CollapsibleContent className={cn(PANEL_MOTION, "work-content outline-none", className)} {...props}>
    <div className="work-steps">{children}</div>
  </CollapsibleContent>
);
