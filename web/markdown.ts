// Markdown from what is in a Quill editor. The server renders it with goldmark
// (GitHub flavoured Markdown), and agents read it as it is.

// Op is an operation of a Delta, Quill's document format. A document is a list
// of inserted texts and images. The attributes of a "\n" are the format of the
// line that it ends.
export interface Op {
  insert?: string | Record<string, unknown>;
  attributes?: Record<string, unknown>;
}

// FileRef is how the text refers to a file: a link with the file's name.
export interface FileRef {
  url: string;
  name: string;
}

// Piece is a run of text with one format, or an image.
interface Piece {
  text: string;
  image: string; // URL; text is then the alternative text
  link: string;
  bold: boolean;
  italic: boolean;
  code: boolean;
}

interface Line {
  pieces: Piece[];
  format: Record<string, unknown>;
}

// toMarkdown returns the document as Markdown, "" if there is nothing in it.
// imageURL returns what to refer to an image by, given its URL in the editor,
// or "" to leave the image out. fileRef does the same for a file, given its key
// in the editor; without it, files are left out.
export function toMarkdown(ops: Op[], imageURL: (src: string) => string, fileRef?: (key: string) => FileRef | null): string {
  const lines = split(ops, imageURL, fileRef);
  const blocks: string[] = [];
  let otherMarker = false; // whether a list here would follow one with the usual marker

  for (let i = 0; i < lines.length; ) {
    // Lines in a row with the same format are one block, or text if they have
    // none of these.
    const format = blockFormat(lines[i]!);
    const start = i;
    while (i < lines.length && blockFormat(lines[i]!) === format) i++;
    const group = lines.slice(start, i);

    let block: string;
    if (format === "code-block") block = codeBlock(group);
    else if (format === "list") block = list(group, otherMarker);
    else block = paragraphs(group);
    if (!block) continue;
    if (format === "blockquote") block = block.replace(/^/gm, "> ").replace(/^> $/gm, ">");
    otherMarker = format === "list" && !otherMarker;
    blocks.push(block);
  }
  return blocks.join("\n\n");
}

// blockFormat returns which of the formats for whole lines a line has.
function blockFormat(line: Line): string | undefined {
  return ["code-block", "list", "blockquote"].find((format) => line.format[format]);
}

// split splits a document into its lines.
function split(ops: Op[], imageURL: (src: string) => string, fileRef?: (key: string) => FileRef | null): Line[] {
  const lines: Line[] = [];
  let pieces: Piece[] = [];
  for (const { insert, attributes = {} } of ops) {
    const piece: Piece = {
      text: "",
      image: "",
      // Quill puts about:blank in the place of links that it does not allow.
      link: typeof attributes.link === "string" && attributes.link !== "about:blank" ? attributes.link : "",
      bold: !!attributes.bold,
      italic: !!attributes.italic,
      code: !!attributes.code,
    };
    if (typeof insert === "string") {
      insert.split("\n").forEach((text, i) => {
        if (i > 0) {
          lines.push({ pieces, format: attributes });
          pieces = [];
        }
        if (text) pieces.push({ ...piece, text, code: piece.code && text.trim() !== "" });
      });
    } else if (typeof insert?.image === "string") {
      const url = imageURL(insert.image);
      if (!url) continue;
      const alt = typeof attributes.alt === "string" ? attributes.alt.replace(/\s+/g, " ") : "";
      pieces.push({ ...piece, code: false, text: alt, image: url });
    } else if (typeof insert?.file === "string") {
      const file = fileRef?.(insert.file);
      if (file) pieces.push({ ...piece, code: false, text: file.name.replace(/\s+/g, " ").trim() || "file", link: file.url });
    }
  }
  if (pieces.length > 0) lines.push({ pieces, format: {} });
  return lines;
}

// codeBlock returns the lines as a block between fences that are longer than
// any backticks in them.
function codeBlock(lines: Line[]): string {
  const code = lines.map((line) => line.pieces.map((p) => (p.image ? "" : p.text)).join("")).join("\n");
  if (!code.trim()) return "";
  const fence = "`".repeat(Math.max(3, longestBackticks(code) + 1));
  return `${fence}\n${code}\n${fence}`;
}

// paragraphs returns lines of text. A line ends in a hard line break, a blank
// line in the editor ends a paragraph.
function paragraphs(lines: Line[]): string {
  return lines
    .map((line) => inline(line.pieces).replace(/\\\\$/, "&#92;")) // goldmark sees no line break after "\\\\"
    .join("\\\n")
    .replace(/^(\\\n)+|(\\\n)+$/g, "")
    .replace(/(\\\n){2,}/g, "\n\n");
}

// list returns the lines as a list, perhaps with lists in it. Two lists in a
// row with the same marker would be one, so the second gets the other marker.
function list(lines: Line[], otherMarker: boolean): string {
  // The items that the next one may be in: the last one of each level.
  const open: { indent: number; ordered: boolean; count: number; width: number }[] = [];
  const out: string[] = [];
  for (const line of lines) {
    const text = inline(line.pieces);
    if (!text) continue;
    const indent = Number(line.format.indent) || 0;
    const ordered = line.format.list === "ordered";
    let last = open.pop();
    while (last && last.indent > indent) {
      // An item further left than all before it continues the outermost list.
      if (open.length === 0) last.indent = indent;
      else last = open.pop();
    }
    let count = 1;
    if (last && last.indent < indent) open.push(last);
    else if (last?.ordered === ordered) count = last.count + 1;

    const marker = ordered ? `${count}${otherMarker ? ")" : "."}` : otherMarker ? "*" : "-";
    out.push(" ".repeat(open.reduce((sum, item) => sum + item.width, 0)) + marker + " " + text);
    open.push({ indent, ordered, count, width: marker.length + 1 });
  }
  return out.join("\n");
}

// The formats that are marked by delimiters around the text, link first: where
// two begin together and end together, the first is the outer one.
const marks = ["link", "bold", "italic"] as const;
type Mark = (typeof marks)[number];

// separator keeps apart what would be one thing. It does not show.
const separator = "<!-- -->";

// Token is a part of a line of Markdown.
interface Token {
  kind: "text" | "open" | "close";
  text: string;
}

// inline returns one line of text as Markdown.
function inline(pieces: Piece[]): string {
  const n = pieces.length;

  // end returns where the stretch with the mark that pieces[i] is in ends.
  const end = (mark: Mark, i: number): number => {
    let j = i + 1;
    while (j < n && pieces[j]![mark] === pieces[i]![mark]) j++;
    if (mark === "link") return j;
    // Split it rather than a link that it ends in the middle of.
    for (let k = i + 1; k < j; k++) {
      const link = pieces[k]!.link;
      if (link && link !== pieces[k - 1]!.link && end("link", k) > j) return k;
    }
    return j;
  };

  const tokens: Token[] = [];
  // The marks around what comes next, the outer ones first. Both says that
  // bold and italic began together, with "***".
  const open: { mark: Mark; end: number; close: string; both: boolean }[] = [];
  // Delimiters do not work next to a space inside: "**bold **" is not bold. So
  // spaces go before the opening and after the closing ones.
  const closeFrom = (level: number) => {
    let spaces = "";
    while (tokens.at(-1)?.kind === "text") {
      const last = tokens.pop()!;
      const text = last.text.trimEnd();
      spaces = last.text.slice(text.length) + spaces;
      if (text) {
        tokens.push({ kind: "text", text });
        break;
      }
    }
    while (open.length > level) tokens.push({ kind: "close", text: open.pop()!.close });
    if (spaces) tokens.push({ kind: "text", text: spaces });
  };
  for (let i = 0; i < n; i++) {
    const p = { ...pieces[i]! };
    const ending = open.findIndex((o) => o.end <= i);
    if (ending >= 0) closeFrom(ending);

    if (!p.image && !p.code) {
      const text = p.text.trimStart();
      if (text !== p.text) tokens.push({ kind: "text", text: p.text.slice(0, p.text.length - text.length) });
      if (!text) continue;
      p.text = text;
    }

    // Open what ends last first, so that what is within it nests.
    const missing = () =>
      marks
        .filter((mark) => p[mark] && !open.some((o) => o.mark === mark))
        .map((mark) => ({ mark, end: end(mark, i) }))
        .sort((a, b) => b.end - a.end);
    let opening = missing();
    // In "***a*b*c***", the delimiter before the c would end the bold text. So
    // end both and begin again, unless a space shows that it begins something.
    const both = open.findIndex((o) => o.both);
    if (both >= 0 && opening.some((o) => o.mark !== "link") && !/\s$/.test(tokens.at(-1)!.text)) {
      closeFrom(both);
      opening = missing();
    }
    const isBoth = ["bold", "italic"].every((mark) => opening.some((o) => o.mark === mark));
    for (const { mark, end } of opening) {
      const delimiter = { link: "[", bold: "**", italic: "*" }[mark];
      tokens.push({ kind: "open", text: delimiter });
      const close = mark === "link" ? `](${destination(p.link)})` : delimiter;
      open.push({ mark, end, close, both: isBoth && mark !== "link" });
    }

    let text: string;
    if (p.image) text = `![${escape(p.text)}](${destination(p.image)})`;
    else if (p.code) text = codeSpan(p.text);
    else if (p.link) text = escape(p.text);
    else text = escapeWithAddresses(p.text);
    // "by`me@example.com`" would be a link from "by" on: goldmark looks for mail
    // addresses before code.
    if (p.code && /^\S*@/.test(p.text) && /[^\s*]\**$/.test(tokens.map((t) => t.text).join(""))) {
      text = separator + text;
    }
    tokens.push({ kind: "text", text });
  }
  closeFrom(0);

  while (separate(tokens)) {} // a change can make the next one necessary
  const texts = tokens.map((t, i) =>
    t.kind === "text" && tokens[i + 1]?.text.startsWith("[") ? escapeBang(t.text) : t.text,
  );
  return escapeStart(texts.join("").trim());
}

// separate changes what is next to the delimiters of bold and italic text so
// that they work. Between punctuation and a letter they would not: "a**(b)**"
// is not bold. The letter outside is then written as a character reference,
// which counts as punctuation. Where one text ends and the next one begins, an
// empty comment tells the delimiters of the two apart. It reports whether it
// changed any text.
function separate(tokens: Token[]): boolean {
  const isDelimiter = (t: Token | undefined) => t !== undefined && t.text.startsWith("*") && t.kind !== "text";
  const first = (t: Token) => String.fromCodePoint(t.text.codePointAt(0)!);
  const last = (t: Token) => [...t.text].at(-1)!;
  const reference = (c: string) => `&#${c.codePointAt(0)};`;

  let changed = false;
  for (let i = 0; i < tokens.length; i++) {
    const t = tokens[i]!;
    if (!isDelimiter(t)) continue;
    let j = i;
    while (isDelimiter(tokens[j + 1]) && tokens[j + 1]!.kind === t.kind) j++;
    const before = tokens[i - 1];
    const after = tokens[j + 1];
    if (t.kind === "close" && after) {
      if (isDelimiter(after)) {
        tokens.splice(j + 1, 0, { kind: "text", text: separator });
      } else if (isPunctuation(last(before!)) && isLetter(first(after))) {
        after.text = reference(first(after)) + after.text.slice(first(after).length);
        changed = true;
      }
    } else if (t.kind === "open" && before) {
      if (isPunctuation(first(after!)) && isLetter(last(before))) {
        before.text = before.text.slice(0, -last(before).length) + reference(last(before));
        changed = true;
      }
    }
    i = j;
  }
  return changed;
}

const isPunctuation = (c: string) => /[\p{P}\p{S}]/u.test(c);
const isLetter = (c: string) => !/\s/.test(c) && !isPunctuation(c); // or a digit or the like

// escape escapes what would be Markdown within a line.
function escape(text: string): string {
  return text.replace(/[\\`*_[\]<~&]/g, (c, i: number) => {
    const before = text[i - 1] ?? "";
    const after = text[i + 1] ?? "";
    const word = /[\p{L}\p{N}]/u;
    switch (c) {
      case "\\": // does nothing before a word (separate may change its last letter)
        return /^[\p{L}\p{N}]{2}/u.test(text.slice(i + 1)) ? c : "\\\\";
      case "_": // does nothing within a word
        return word.test(before) && word.test(after) ? c : "\\_";
      case "<": // begins a tag or a link
        return /[\s\d]/.test(after) ? c : "\\<";
      case "&": // begins a character reference
        return /^&(#\d+|#x[\da-f]+|[a-z][a-z\d]*);/i.test(text.slice(i)) ? "\\&" : c;
      default:
        return "\\" + c;
    }
  });
}

// What the server makes a link of by itself: web and mail addresses.
const address =
  /(?<![\p{L}\p{N}])(?:(?:(?:https?|ftp):\/\/|www\.)[^\s<>]+|\w[\w.+-]*@[a-z\d](?:[a-z\d-]*[a-z\d])?(?:\.[a-z\d](?:[a-z\d-]*[a-z\d])?)+)/giu;

// escapeWithAddresses is like escape, but leaves addresses alone and marks them
// as links: the server would put backslashes and asterisks into the link.
function escapeWithAddresses(text: string): string {
  let out = "";
  let done = 0;
  for (const match of text.matchAll(address)) {
    let link = match[0].replace(/[.,;:!?'"*_~]+$/, "");
    while (link.endsWith(")") && link.split(")").length > link.split("(").length) {
      link = link.slice(0, -1).replace(/[.,;:!?'"*_~]+$/, "");
    }
    if (!/^(\w+:\/\/.*[\p{L}\p{N}]|www\..*[\p{L}\p{N}]|.+@)/iu.test(link)) continue;
    out += escape(text.slice(done, match.index));
    if (/^www\./i.test(link)) out = `${escapeBang(out)}[${escape(link)}](${destination("http://" + link)})`;
    else out += `<${link}>`;
    done = match.index + link.length;
  }
  return out + escape(text.slice(done));
}

// escapeBang escapes a "!" at the end of text that comes before a link, which
// would be an image with it.
function escapeBang(text: string): string {
  return text.replace(/!$/, "\\!");
}

// escapeStart escapes what would make a line something other than text, such
// as a heading or a list item.
function escapeStart(line: string): string {
  return line
    .replace(/^(?=(?:#{1,6}|[-+])(?:\s|$)|>)/, "\\")
    .replace(/^(\d{1,9})(?=[.)](?:\s|$))/, "$1\\")
    .replace(/^(?=\[(?:\\.|[^\\\]])*\]:)/, "&#8203;") // a link definition, after code with "]:" in it
    .replace(/^(?=(?:=+|[\s:|-]*-[\s:|-]*)$)/, "\\"); // under a heading or a table's head
}

// codeSpan returns inline code between more backticks than there are in it.
function codeSpan(code: string): string {
  const ticks = "`".repeat(longestBackticks(code) + 1);
  // One space at both ends is not part of the code.
  const pad = /^`|`$|^ .* $/.test(code) ? " " : "";
  return ticks + pad + code + pad + ticks;
}

function longestBackticks(text: string): number {
  return Math.max(0, ...(text.match(/`+/g) ?? []).map((run) => run.length));
}

// destination returns a URL as it goes between the parentheses of a link.
function destination(url: string): string {
  return url
    .replace(/[\s()<>\\]/g, (c) => "%" + c.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0"))
    .replace(/&(?=#?\w+;)/g, "&amp;");
}
