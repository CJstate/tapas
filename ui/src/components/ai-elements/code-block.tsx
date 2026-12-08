"use client";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { CopyButton } from "@/components/CopyButton";
import { CheckIcon, CopyIcon, FileTextIcon } from "lucide-react";
import { PANEL_MOTION } from "./motion";
import {
  type ComponentProps,
  createContext,
  type HTMLAttributes,
  type ReactNode,
  useContext,
  useEffect,
  useState,
} from "react";
import { highlight } from "@/features/chat/highlight";
import type { HighlightToken } from "streamdown";

type CodeBlockProps = HTMLAttributes<HTMLDivElement> & {
  code: string;
  language: string;
  showLineNumbers?: boolean;
  /**
   * Names the code for a screen reader and lets the keyboard scroll it, for
   * a block that keeps a set height (the file viewer).
   */
  scrollLabel?: string;
};

type CodeBlockContextType = {
  code: string;
};

const CodeBlockContext = createContext<CodeBlockContextType>({
  code: "",
});

// Tokens drawn as spans by React, colored by the --code-* variables
// of theme.css, so one render serves light and dark and no HTML string with
// style attributes is set (the page policy refuses those).
export const CodeBlock = ({
  code,
  language,
  showLineNumbers = false,
  scrollLabel,
  className,
  children,
  ...props
}: CodeBlockProps) => {
  const [lines, setLines] = useState<HighlightToken[][] | null>(null);

  useEffect(() => {
    let current = true;
    setLines(null);
    void highlight(code, language).then((r) => {
      if (current) setLines(r?.tokens ?? null);
    });
    return () => {
      current = false;
    };
  }, [code, language]);

  const shown: HighlightToken[][] = lines ?? code.split("\n").map((content) => [{ content }]);

  return (
    <CodeBlockContext.Provider value={{ code }}>
      <div
        className={cn(
          "group relative w-full overflow-hidden rounded-md border bg-background text-foreground",
          className
        )}
        {...props}
      >
        <div className="relative">
          <pre
            className="m-0 overflow-auto p-4 font-mono text-sm"
            {...(scrollLabel ? { tabIndex: 0, role: "region", "aria-label": scrollLabel } : {})}
          >
            <code>
              {shown.map((line, i) => (
                <span className="block" key={i}>
                  {showLineNumbers && (
                    <span className="mr-4 inline-block min-w-10 select-none text-right text-muted-foreground">
                      {i + 1}
                    </span>
                  )}
                  {line.map((t, j) => (
                    <span key={j} style={{ color: t.color }}>
                      {t.content}
                    </span>
                  ))}
                  {"\n"}
                </span>
              ))}
            </code>
          </pre>
          {children && (
            <div className="absolute top-2 right-2 flex items-center gap-2">
              {children}
            </div>
          )}
        </div>
      </div>
    </CodeBlockContext.Provider>
  );
};

export type FileViewerProps = {
  /** The file's name, shown over the code. */
  name: string;
  /** The whole path, shown on hover. */
  path?: string;
  /** After the name, such as the language and how long the file is ("TypeScript · 19 lines"). */
  meta?: string;
  /** After the meta, such as that the step failed. */
  note?: ReactNode;
  code: string;
  language: string;
  /** Closed, the card is its header alone. Open unless said otherwise. */
  defaultOpen?: boolean;
  className?: string;
};

/**
 * A file in a reply, as a card: a header with the file's name, what it is
 * and a copy button, over its contents, colored, with line numbers. A click
 * on the header opens and closes the contents. They keep a set height
 * (.file-viewer in pages.css); a longer file scrolls inside it.
 */
export const FileViewer = ({ name, path, meta, note, code, language, defaultOpen = true, className }: FileViewerProps) => (
  <Collapsible defaultOpen={defaultOpen} className={cn("file-viewer", className)}>
    <div className="file-viewer-head">
      <CollapsibleTrigger className="file-viewer-toggle" title={path}>
        <FileTextIcon className="file-viewer-icon" aria-hidden="true" />
        <span className="file-viewer-name">{name}</span>
        {meta && <span className="file-viewer-meta">{meta}</span>}
        {note}
      </CollapsibleTrigger>
      <CopyButton text={() => code} label={`Copy ${name}`} className="file-viewer-copy" />
    </div>
    <CollapsibleContent className={cn(PANEL_MOTION, "outline-none")}>
      {/* Without the file's last line break, which would draw as an empty numbered line. */}
      <CodeBlock code={code.replace(/\n$/, "")} language={language} showLineNumbers scrollLabel={`Contents of ${name}`} className="file-viewer-code" />
    </CollapsibleContent>
  </Collapsible>
);

export type CodeBlockCopyButtonProps = ComponentProps<typeof Button> & {
  onCopy?: () => void;
  onError?: (error: Error) => void;
  timeout?: number;
};

export const CodeBlockCopyButton = ({
  onCopy,
  onError,
  timeout = 2000,
  children,
  className,
  ...props
}: CodeBlockCopyButtonProps) => {
  const [isCopied, setIsCopied] = useState(false);
  const { code } = useContext(CodeBlockContext);

  const copyToClipboard = async () => {
    if (typeof window === "undefined" || !navigator?.clipboard?.writeText) {
      onError?.(new Error("Clipboard API not available"));
      return;
    }

    try {
      await navigator.clipboard.writeText(code);
      setIsCopied(true);
      onCopy?.();
      setTimeout(() => setIsCopied(false), timeout);
    } catch (error) {
      onError?.(error as Error);
    }
  };

  const Icon = isCopied ? CheckIcon : CopyIcon;

  return (
    <Button
      className={cn("shrink-0", className)}
      onClick={copyToClipboard}
      size="icon"
      variant="ghost"
      {...props}
    >
      {children ?? <Icon size={14} />}
    </Button>
  );
};
