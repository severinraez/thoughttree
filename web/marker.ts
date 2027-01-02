// The user's highlights in the text of memos. The page has them as JSON
// (#highlights), each with its words and the text around them. They are looked
// up in the text as it is now, and drawn with the CSS Custom Highlight API,
// which leaves the HTML alone: live.ts compares it to find what has changed,
// and what is quoted or copied has no trace of them. A highlight whose words
// an agent changed is not found, and so not drawn.
//
// Agents are neither shown nor told of highlights.

// Stored is a highlight as the server has it (store.Highlight).
interface Stored {
  id: string;
  text: string;
  before?: string;
  after?: string;
  start: number;
}

// Found is a highlight found in a memo's text, from one letter to before another.
export interface Found {
  id: string; // empty until the server has given it one
  start: number;
  end: number;
}

// Letters is the text of a memo without its spaces, as those depend on how the
// HTML is laid out. Places in it say where a highlight is. The rows of a sorted
// table are in the order the memo has them in.
interface Letters {
  text: string;
  nodes: { node: Text; start: number; end: number }[]; // and which letters are in each
  raw: string; // the text with its spaces
  rawAt: number[]; // where each letter is in raw
}

// What is not text of the memo itself: the questions, buttons, the titles of
// linked memos, which change with those, and diagrams, which are code until
// they are drawn.
const notText = "[data-asked], button, .memo-chip, svg, figure, pre:has(> code.language-mermaid)";

const around = 32; // letters stored before and after a highlight
const enough = 8; // letters around it that tell a place from another
const long = 20; // letters that hardly occur twice by chance

const supported = typeof Highlight === "function" && "highlights" in CSS;
const drawn = supported ? new Highlight() : undefined;
if (drawn) CSS.highlights.set("user", drawn);

const found = new Map<string, Found[]>(); // by memo ID

// contentsOf returns the elements with the memo's text: two if it is split (split.ts).
const contentsOf = (memoID: string) => [
  ...(document.getElementById(memoID)?.querySelectorAll<HTMLElement>("[data-content]") ?? []),
];

function lettersOf(content: HTMLElement): Letters {
  const letters: Letters = { text: "", nodes: [], raw: "", rawAt: [] };
  const add = (node: Node): void => {
    if (node instanceof Text) {
      const { data } = node;
      const start = letters.text.length;
      for (let i = 0; i < data.length; i++) {
        if (/\s/.test(data[i]!)) continue;
        letters.text += data[i];
        letters.rawAt.push(letters.raw.length + i);
      }
      letters.nodes.push({ node, start, end: letters.text.length });
      letters.raw += data;
      return;
    }
    if (!(node instanceof Element) || node.matches(notText)) return;
    const children = [...node.childNodes];
    if (node instanceof HTMLTableSectionElement && node.rows[0]?.dataset.row !== undefined) {
      // Sorted (sort.ts). What is between the rows is only space.
      const place = (child: Node) => (child instanceof HTMLElement ? Number(child.dataset.row) : -1);
      children.sort((a, b) => place(a) - place(b));
    }
    children.forEach(add);
  };
  add(content);
  return letters;
}

const squeeze = (s: string) => s.replace(/\s+/g, "");

// find looks for a highlight in the text. Where its words occur several times,
// the text around them decides, and then the place it was made at. It
// rather returns nothing than a wrong place.
function find({ text }: Letters, h: Stored): Found | undefined {
  const words = squeeze(h.text);
  if (!words) return undefined;
  const before = squeeze(h.before ?? "");
  const after = squeeze(h.after ?? "");
  let best: number[] = [];
  let most = -1;
  for (let i = text.indexOf(words); i >= 0; i = text.indexOf(words, i + 1)) {
    let same = 0;
    for (let n = 1; n <= before.length && text[i - n] === before[before.length - n]; n++) same++;
    for (let n = 0; n < after.length && text[i + words.length + n] === after[n]; n++) same++;
    if (same > most) [best, most] = [[], same];
    if (same === most) best.push(i);
  }
  const start = best.length > 1 ? best.find((i) => i === h.start) : best[0];
  if (start === undefined) return undefined;
  const sure = words.length >= long && text.indexOf(words) === text.lastIndexOf(words);
  if (!sure && most < Math.min(enough, before.length + after.length)) return undefined;
  return { id: h.id, start, end: start + words.length };
}

// rangesOf returns where a highlight is on the page: a range in each text node,
// as the rows of a sorted table are not next to each other.
function rangesOf({ nodes }: Letters, { start, end }: Found): Range[] {
  const ranges: Range[] = [];
  for (const { node, start: from, end: to } of nodes) {
    // One of only spaces counts if it is between two of the letters.
    if (from === to ? from <= start || from >= end : to <= start || from >= end) continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    if (from <= start) range.setStart(node, offsetOf(node, start - from));
    if (to >= end && from !== to) range.setEnd(node, offsetOf(node, end - 1 - from) + 1);
    ranges.push(range);
  }
  return ranges;
}

// offsetOf returns where the nth letter of the node is in it.
function offsetOf({ data }: Text, n: number): number {
  for (let i = 0; i < data.length; i++) if (!/\s/.test(data[i]!) && n-- === 0) return i;
  return data.length;
}

function draw(): void {
  if (!drawn) return;
  drawn.clear();
  for (const [memoID, all] of found) {
    if (all.length === 0) continue;
    for (const letters of contentsOf(memoID).map(lettersOf)) for (const h of all) for (const range of rangesOf(letters, h)) drawn.add(range);
  }
}

// update finds all highlights anew.
function update(): void {
  found.clear();
  const stored = JSON.parse(document.getElementById("highlights")?.textContent || "{}") as Record<string, Stored[]>;
  for (const [memoID, all] of Object.entries(stored)) {
    const [content] = contentsOf(memoID);
    if (!content) continue;
    const letters = lettersOf(content);
    found.set(
      memoID,
      all.map((h) => find(letters, h)).filter((h) => h !== undefined),
    );
  }
  draw();
}

if (drawn) {
  update();
  document.addEventListener("live:refreshed", update);
  // What the scripts change in the text, such as the order of a sorted table.
  const canvas = document.getElementById("canvas");
  const inForm = ({ target }: MutationRecord) => target instanceof Element && target.closest("form") !== null;
  if (canvas) {
    new MutationObserver((changes) => {
      if (!changes.every(inForm)) update();
    }).observe(canvas, { childList: true, subtree: true });
  }
}

// Passage is a part of a memo's text that the user selected.
export interface Passage {
  memoID: string;
  letters: Letters;
  start: number;
  end: number;
}

// passageOf returns what can be highlighted of the range: the part in the text
// of the memo that it starts in, or nothing if there is none.
export function passageOf(range: Range): Passage | undefined {
  const from = range.startContainer;
  const el = from instanceof Element ? from : from.parentElement;
  const content = el?.closest<HTMLElement>("[data-memo] [data-content]");
  const memoID = content?.closest("[data-memo]")?.id;
  if (!supported || !content || !memoID || el!.closest("[data-asked]")) return undefined;
  const letters = lettersOf(content);
  let [start, end, count] = [Infinity, 0, 0];
  for (const { node, start: from } of letters.nodes) {
    if (!range.intersectsNode(node)) continue;
    const first = node === range.startContainer ? range.startOffset : 0;
    const last = node === range.endContainer ? range.endOffset : node.data.length;
    const before = squeeze(node.data.slice(0, first)).length;
    const inside = squeeze(node.data.slice(first, last)).length;
    if (inside === 0) continue;
    start = Math.min(start, from + before);
    end = Math.max(end, from + before + inside);
    count += inside;
  }
  // Rows next to each other in a sorted table may be apart in the memo.
  return count > 0 && count === end - start ? { memoID, letters, start, end } : undefined;
}

// highlightsOver returns the IDs of the highlights that cover the whole passage.
export function highlightsOver({ memoID, start, end }: Passage): string[] {
  return (found.get(memoID) ?? []).filter((h) => h.start <= start && h.end >= end).map((h) => h.id);
}

// rectsOf returns where the lines of a memo's highlight are in the window.
export function rectsOf(memoID: string, id: string): DOMRect[] {
  const h = found.get(memoID)?.find((h) => h.id === id);
  if (!h) return [];
  return contentsOf(memoID).flatMap((content) =>
    rangesOf(lettersOf(content), h).flatMap((range) => [...range.getClientRects()]),
  );
}

// holds reports whether the point is in the rectangle.
export const holds = (r: DOMRect, x: number, y: number) => x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;

// highlightsAt returns the IDs of the memo's highlights at a point of the window.
export function highlightsAt(memoID: string, x: number, y: number): string[] {
  return (found.get(memoID) ?? []).filter((h) => h.id && rectsOf(memoID, h.id).some((r) => holds(r, x, y))).map((h) => h.id);
}

// send has the server change a memo's highlights. The page is updated after
// that; if it fails, update shows again what the server has.
async function send(memoID: string, fields: URLSearchParams): Promise<void> {
  let problem = "the server cannot be reached.";
  try {
    const res = await fetch(`${location.pathname}/memos/${memoID}/highlights`, { method: "POST", body: fields });
    if (res.ok) return;
    problem = (await res.text()).trim();
  } catch {
    // The server cannot be reached.
  }
  update();
  alert(`The highlight was not saved: ${problem}`);
}

// highlight highlights a passage. The highlights it overlaps become part of it.
export function highlight({ memoID, letters, start, end }: Passage): void {
  const all = found.get(memoID) ?? [];
  // Highlights drawn over each other already may reach further together.
  const merged = new Set<Found>();
  for (let size = -1; size !== merged.size; ) {
    size = merged.size;
    for (const h of all) {
      if (h.start >= end || h.end <= start) continue;
      merged.add(h);
      start = Math.min(start, h.start);
      end = Math.max(end, h.end);
    }
  }
  found.set(memoID, [...all.filter((h) => !merged.has(h)), { id: "", start, end }]);
  draw();
  const { raw, rawAt } = letters;
  const from = rawAt[start]!;
  const to = rawAt[end - 1]! + 1;
  const add: Omit<Stored, "id"> = {
    text: raw.slice(from, to),
    before: raw.slice(rawAt[Math.max(0, start - around)], from),
    after: raw.slice(to, (rawAt[Math.min(rawAt.length, end + around) - 1] ?? to) + 1),
    start,
  };
  const fields = new URLSearchParams({ add: JSON.stringify(add) });
  for (const h of merged) if (h.id) fields.append("remove", h.id);
  void send(memoID, fields);
}

// unhighlight removes highlights from a memo.
export function unhighlight(memoID: string, ids: string[]): void {
  found.set(
    memoID,
    (found.get(memoID) ?? []).filter((h) => !ids.includes(h.id)),
  );
  draw();
  void send(memoID, new URLSearchParams(ids.map((id) => ["remove", id])));
}
