import type { ReactNode } from "react";
import { safeExternalHref } from "../lib/format";

function renderInline(text: string, keyPrefix: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  const pattern = /(`[^`]+`|\*\*[^*]+\*\*|\*[^*]+\*|\[([^\]]+)\]\(([^)]+)\))/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let idx = 0;

  while ((match = pattern.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    const key = `${keyPrefix}-${idx++}`;
    if (token.startsWith("`") && token.endsWith("`")) {
      nodes.push(
        <code
          key={key}
          className="rounded bg-zinc-100 px-1 py-0.5 font-mono text-[11px] text-zinc-800 dark:bg-zinc-800 dark:text-zinc-200"
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith("**") && token.endsWith("**")) {
      nodes.push(
        <strong key={key} className="font-semibold text-zinc-900 dark:text-zinc-100">
          {token.slice(2, -2)}
        </strong>,
      );
    } else if (token.startsWith("*") && token.endsWith("*")) {
      nodes.push(
        <em key={key} className="italic">
          {token.slice(1, -1)}
        </em>,
      );
    } else if (match[2] && match[3]) {
      const href = safeExternalHref(match[3]);
      if (href) {
        nodes.push(
          <a
            key={key}
            href={href}
            target="_blank"
            rel="noopener noreferrer"
            className="underline decoration-zinc-400 underline-offset-2 transition hover:text-zinc-900 dark:decoration-zinc-600 dark:hover:text-zinc-100"
          >
            {match[2]}
          </a>,
        );
      } else {
        nodes.push(match[2]);
      }
    }
    lastIndex = match.index + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

export function MarkdownView({
  content,
  emptyText = "暂无内容",
}: {
  content: string;
  emptyText?: string;
}) {
  const trimmed = content.trim();
  if (!trimmed) {
    return <p className="text-xs text-zinc-400 dark:text-zinc-500">{emptyText}</p>;
  }

  const lines = trimmed.replace(/\r\n/g, "\n").split("\n");
  const blocks: ReactNode[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (line.trim().startsWith("```")) {
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith("```")) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(
        <pre
          key={`code-${blocks.length}`}
          className="overflow-x-auto rounded-lg border border-zinc-200 bg-zinc-50 p-3 font-mono text-[11px] leading-relaxed text-zinc-800 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-200"
        >
          <code>{codeLines.join("\n")}</code>
        </pre>,
      );
      continue;
    }

    if (!line.trim()) {
      i++;
      continue;
    }

    const headingMatch = /^(#{1,3})\s+(.+)$/.exec(line);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const text = headingMatch[2];
      const cls =
        level === 1
          ? "text-sm font-semibold text-zinc-900 dark:text-zinc-100"
          : level === 2
            ? "text-xs font-semibold text-zinc-900 dark:text-zinc-100"
            : "text-xs font-medium text-zinc-800 dark:text-zinc-200";
      blocks.push(
        <div key={`h-${blocks.length}`} className={`${cls} pt-1`}>
          {renderInline(text, `h-${blocks.length}`)}
        </div>,
      );
      i++;
      continue;
    }

    if (line.trim().startsWith("> ")) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith("> ")) {
        quoteLines.push(lines[i].trim().slice(2));
        i++;
      }
      blocks.push(
        <blockquote
          key={`q-${blocks.length}`}
          className="border-l-2 border-zinc-300 pl-3 text-xs text-zinc-600 dark:border-zinc-700 dark:text-zinc-400"
        >
          {quoteLines.map((ql, qi) => (
            <p key={qi}>{renderInline(ql, `q-${blocks.length}-${qi}`)}</p>
          ))}
        </blockquote>,
      );
      continue;
    }

    if (/^\s*[-*]\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-*]\s+/, ""));
        i++;
      }
      blocks.push(
        <ul key={`ul-${blocks.length}`} className="space-y-1 pl-4 text-xs text-zinc-700 dark:text-zinc-300">
          {items.map((it, ii) => {
            const checked = /^\[x\]\s+/i.test(it);
            const unchecked = /^\[ \]\s+/.test(it);
            if (checked || unchecked) {
              const label = it.replace(/^\[[x ]\]\s+/i, "");
              return (
                <li key={ii} className="flex list-none items-start gap-1.5 -ml-4">
                  <span
                    aria-hidden="true"
                    className={`mt-0.5 inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center rounded border text-[9px] ${
                      checked
                        ? "border-zinc-800 bg-zinc-800 text-white dark:border-zinc-200 dark:bg-zinc-200 dark:text-zinc-900"
                        : "border-zinc-300 dark:border-zinc-700"
                    }`}
                  >
                    {checked ? "✓" : ""}
                  </span>
                  <span className={checked ? "line-through text-zinc-400" : ""}>
                    {renderInline(label, `chk-${blocks.length}-${ii}`)}
                  </span>
                </li>
              );
            }
            return (
              <li key={ii} className="list-disc">
                {renderInline(it, `li-${blocks.length}-${ii}`)}
              </li>
            );
          })}
        </ul>,
      );
      continue;
    }

    if (/^\s*\d+\.\s+/.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*\d+\.\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*\d+\.\s+/, ""));
        i++;
      }
      blocks.push(
        <ol key={`ol-${blocks.length}`} className="list-decimal space-y-1 pl-4 text-xs text-zinc-700 dark:text-zinc-300">
          {items.map((it, ii) => (
            <li key={ii}>{renderInline(it, `oli-${blocks.length}-${ii}`)}</li>
          ))}
        </ol>,
      );
      continue;
    }

    const paraLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== "" &&
      !lines[i].trim().startsWith("```") &&
      !/^(#{1,3})\s+/.test(lines[i]) &&
      !lines[i].trim().startsWith("> ") &&
      !/^\s*[-*]\s+/.test(lines[i]) &&
      !/^\s*\d+\.\s+/.test(lines[i])
    ) {
      paraLines.push(lines[i]);
      i++;
    }
    blocks.push(
      <p key={`p-${blocks.length}`} className="whitespace-pre-wrap text-xs leading-relaxed text-zinc-700 dark:text-zinc-300">
        {renderInline(paraLines.join("\n"), `p-${blocks.length}`)}
      </p>,
    );
  }

  return <div className="space-y-2">{blocks}</div>;
}
