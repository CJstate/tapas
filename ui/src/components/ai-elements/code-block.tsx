"use client";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { CheckIcon, CopyIcon } from "lucide-react";
import {
  type ComponentProps,
  createContext,
  type HTMLAttributes,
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
  code: string;
  language: string;
  className?: string;
};

/**
 * A file in a reply: its name over its contents, colored, with line
 * numbers. It keeps a set height (.file-viewer in pages.css); a longer file
 * scrolls inside it.
 */
export const FileViewer = ({ name, path, code, language, className }: FileViewerProps) => (
  <figure className={cn("file-viewer", className)}>
    <figcaption className="file-viewer-name" title={path}>
      {name}
    </figcaption>
    <CodeBlock code={code} language={language} showLineNumbers scrollLabel={`Contents of ${name}`} className="file-viewer-code" />
  </figure>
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
