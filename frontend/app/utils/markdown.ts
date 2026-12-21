// A parser for the markdown Discord shows in messages. It builds a tree that DiscordText renders with Vue, so no HTML
// from a message ever reaches the page.

export type Inline =
  | { kind: "text"; text: string }
  | { kind: "code"; text: string }
  | { kind: "strong" | "em" | "underline" | "strike" | "spoiler"; children: Inline[] }
  | { kind: "link"; url: string; children: Inline[] }
  | { kind: "emoji"; name: string; url: string }
  | { kind: "user"; id: string }
  | { kind: "channel"; id: string }
  | { kind: "role"; id: string }
  | { kind: "time"; unix: number; style: string };

export type Block =
  | { kind: "paragraph"; children: Inline[] }
  | { kind: "heading"; level: 1 | 2 | 3; children: Inline[] }
  | { kind: "subtext"; children: Inline[] }
  | { kind: "codeblock"; lang: string; text: string }
  | { kind: "quote"; children: Block[] }
  | { kind: "list"; ordered: boolean; start: number; items: Block[][] };

type Rule = { pattern: RegExp; parse: (match: RegExpExecArray) => Inline };

// Rules are tried in order at every position. All are sticky, so they only match right there.
const inlineRules: Rule[] = [
  { pattern: /\\([*_~`|\\<>#\-[\]()])/y, parse: (m) => ({ kind: "text", text: m[1]! }) },
  { pattern: /``([\s\S]+?)``/y, parse: (m) => ({ kind: "code", text: m[1]!.trim() }) },
  { pattern: /`([^`\n]+?)`/y, parse: (m) => ({ kind: "code", text: m[1]! }) },
  {
    pattern: /<(a?):(\w+):(\d+)>/y,
    parse: (m) => ({ kind: "emoji", name: m[2]!, url: `https://cdn.discordapp.com/emojis/${m[3]}.${m[1] ? "gif" : "webp"}?size=96` }),
  },
  { pattern: /<@&(\d+)>/y, parse: (m) => ({ kind: "role", id: m[1]! }) },
  { pattern: /<@!?(\d+)>/y, parse: (m) => ({ kind: "user", id: m[1]! }) },
  { pattern: /<#(\d+)>/y, parse: (m) => ({ kind: "channel", id: m[1]! }) },
  { pattern: /<t:(-?\d+)(?::([tTdDfFR]))?>/y, parse: (m) => ({ kind: "time", unix: Number(m[1]), style: m[2] ?? "f" }) },
  { pattern: /<(https?:\/\/[^\s>]+)>/y, parse: (m) => ({ kind: "link", url: m[1]!, children: [{ kind: "text", text: m[1]! }] }) },
  { pattern: /\[([^\]\n]+)\]\(<?(https?:\/\/[^\s)>]+)>?\)/y, parse: (m) => ({ kind: "link", url: m[2]!, children: parseInline(m[1]!) }) },
  { pattern: /https?:\/\/[^\s<]*[^\s<.,:;"')\]!?*_~|]/y, parse: (m) => ({ kind: "link", url: m[0], children: [{ kind: "text", text: m[0] }] }) },
  { pattern: /\|\|([\s\S]+?)\|\|/y, parse: (m) => ({ kind: "spoiler", children: parseInline(m[1]!) }) },
  { pattern: /\*\*([\s\S]+?)\*\*(?!\*)/y, parse: (m) => ({ kind: "strong", children: parseInline(m[1]!) }) },
  { pattern: /__([\s\S]+?)__(?!_)/y, parse: (m) => ({ kind: "underline", children: parseInline(m[1]!) }) },
  { pattern: /~~([\s\S]+?)~~/y, parse: (m) => ({ kind: "strike", children: parseInline(m[1]!) }) },
  { pattern: /\*(?![\s*])([^*\n]+?)\*(?!\*)/y, parse: (m) => ({ kind: "em", children: parseInline(m[1]!) }) },
  { pattern: /_(?![\s_])([^_\n]+?)_(?![\w])/y, parse: (m) => ({ kind: "em", children: parseInline(m[1]!) }) },
];

// parseInline turns text into styled pieces: bold, links, emojis, mentions and so on.
export function parseInline(text: string): Inline[] {
  const out: Inline[] = [];
  let plain = "";
  const flush = () => {
    if (plain) {
      out.push({ kind: "text", text: plain });
      plain = "";
    }
  };

  let i = 0;
  outer: while (i < text.length) {
    for (const rule of inlineRules) {
      // Like Discord, _italics_ only start at the start of a word.
      if (rule.pattern.source.startsWith("_") && i > 0 && /\w/.test(text[i - 1]!)) {
        continue;
      }
      rule.pattern.lastIndex = i;
      const match = rule.pattern.exec(text);
      if (match) {
        flush();
        out.push(rule.parse(match));
        i += match[0].length;
        continue outer;
      }
    }
    plain += text[i];
    i++;
  }
  flush();
  return out;
}

const listItem = /^(\s*)([-*]|\d+\.)\s+(.*)$/;

// parseMarkdown splits text into blocks: paragraphs, headings, quotes, lists and code blocks.
export function parseMarkdown(text: string): Block[] {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  const blocks: Block[] = [];
  let paragraph: string[] = [];
  const flush = () => {
    if (paragraph.length) {
      blocks.push({ kind: "paragraph", children: parseInline(paragraph.join("\n")) });
      paragraph = [];
    }
  };

  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]!;

    const fence = line.match(/^```([\w+-]*)\s*(.*)$/);
    if (fence) {
      flush();
      // ```text``` on one line is a code block too.
      const sameLine = fence[2]!.match(/^(.*?)```\s*$/);
      if (sameLine) {
        blocks.push({ kind: "codeblock", lang: "", text: (fence[1] ? fence[1] + " " : "") + sameLine[1] });
        continue;
      }
      const code: string[] = fence[2] ? [fence[2]] : [];
      let end = i + 1;
      while (end < lines.length && !lines[end]!.trimEnd().endsWith("```")) {
        code.push(lines[end]!);
        end++;
      }
      if (end < lines.length) {
        const last = lines[end]!.trimEnd().slice(0, -3);
        if (last) code.push(last);
      }
      blocks.push({ kind: "codeblock", lang: fence[1]!, text: code.join("\n") });
      i = end;
      continue;
    }

    if (line.startsWith(">>> ")) {
      flush();
      blocks.push({ kind: "quote", children: parseMarkdown([line.slice(4), ...lines.slice(i + 1)].join("\n")) });
      break;
    }

    if (line.startsWith("> ") || line === ">") {
      flush();
      const quoted: string[] = [];
      while (i < lines.length && (lines[i]!.startsWith("> ") || lines[i] === ">")) {
        quoted.push(lines[i]!.slice(2));
        i++;
      }
      i--;
      blocks.push({ kind: "quote", children: parseMarkdown(quoted.join("\n")) });
      continue;
    }

    const heading = line.match(/^(#{1,3}) (.+)$/);
    if (heading) {
      flush();
      blocks.push({ kind: "heading", level: heading[1]!.length as 1 | 2 | 3, children: parseInline(heading[2]!) });
      continue;
    }

    if (line.startsWith("-# ")) {
      flush();
      blocks.push({ kind: "subtext", children: parseInline(line.slice(3)) });
      continue;
    }

    const item = line.match(listItem);
    if (item) {
      flush();
      const ordered = item[2]!.endsWith(".");
      const indent = item[1]!.length;
      const items: Block[][] = [];
      let start = ordered ? Number.parseInt(item[2]!, 10) : 1;
      // An item's own lines and deeper indented items belong to it.
      while (i < lines.length) {
        const current = lines[i]!.match(listItem);
        if (!current || current[1]!.length !== indent || current[2]!.endsWith(".") !== ordered) {
          break;
        }
        const body = [current[3]!];
        i++;
        while (i < lines.length && lines[i]!.trim() !== "" && /^\s+/.test(lines[i]!) && lines[i]!.match(/^\s*/)![0].length > indent) {
          body.push(lines[i]!.slice(indent + 2));
          i++;
        }
        items.push(parseMarkdown(body.join("\n")));
      }
      i--;
      blocks.push({ kind: "list", ordered, start, items });
      continue;
    }

    paragraph.push(line);
  }
  flush();
  return blocks;
}

// formatTimestamp shows a Discord <t:unix:style> timestamp the way Discord does.
export function formatTimestamp(unix: number, style: string): string {
  const date = new Date(unix * 1000);
  switch (style) {
    case "t":
      return date.toLocaleTimeString(undefined, { timeStyle: "short" });
    case "T":
      return date.toLocaleTimeString(undefined, { timeStyle: "medium" });
    case "d":
      return date.toLocaleDateString(undefined, { dateStyle: "short" });
    case "D":
      return date.toLocaleDateString(undefined, { dateStyle: "long" });
    case "F":
      return date.toLocaleString(undefined, { dateStyle: "full", timeStyle: "short" });
    case "R": {
      const seconds = Math.round((unix * 1000 - Date.now()) / 1000);
      const units: [Intl.RelativeTimeFormatUnit, number][] = [
        ["year", 31536000],
        ["month", 2592000],
        ["day", 86400],
        ["hour", 3600],
        ["minute", 60],
        ["second", 1],
      ];
      const [unit, length] = units.find(([, length]) => Math.abs(seconds) >= length) ?? ["second", 1];
      return new Intl.RelativeTimeFormat(undefined, { numeric: "auto" }).format(Math.round(seconds / length), unit);
    }
    default:
      return date.toLocaleString(undefined, { dateStyle: "long", timeStyle: "short" });
  }
}

// plainText strips markdown from text, for places that can't show it like the page title.
export function plainText(text: string): string {
  return text
    .replace(/<a?:(\w+):\d+>/g, ":$1:")
    .replace(/<[@#][!&]?\d+>/g, "")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/[*_~|`]/g, "")
    .trim();
}
