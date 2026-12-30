import type { ComponentProps, ReactNode } from "react";
import ReactMarkdown, { type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";

const INLINE_ELEMENTS = ["p", "strong", "em", "del", "code", "br"];
const INLINE_ELEMENTS_WITH_LINKS = [...INLINE_ELEMENTS, "a"];

const COMPONENTS = {
  p: InlineParagraph,
  a: InlineLink,
  code: InlineCode,
};

/**
 * Short agent text, such as a score summary, on the line where it stands.
 * It shows emphasis, code, and links. Headings and lists become plain text,
 * and raw HTML stays visible text. The parent sets the size and the color.
 */
export function InlineMarkdown({
  content,
  links = true,
}: {
  content: string;
  /** Turn off inside a button or a summary, where a link cannot stand. */
  links?: boolean;
}) {
  return (
    <ReactMarkdown
      remarkPlugins={[[remarkGfm, { singleTilde: false }]]}
      allowedElements={links ? INLINE_ELEMENTS_WITH_LINKS : INLINE_ELEMENTS}
      unwrapDisallowed
      components={COMPONENTS}
    >
      {content}
    </ReactMarkdown>
  );
}

function InlineParagraph({ children }: { children?: ReactNode }) {
  return <>{children}</>;
}

function InlineLink({ children, href, node: _node }: ComponentProps<"a"> & ExtraProps) {
  if (!href) {
    return <>{children}</>;
  }
  return (
    <a href={href} target="_blank" rel="noopener noreferrer" className="underline underline-offset-2">
      {children}
    </a>
  );
}

function InlineCode({ children }: { children?: ReactNode }) {
  return <code className="rounded-[4px] bg-muted px-1 py-px font-mono text-[0.92em] break-words">{children}</code>;
}
