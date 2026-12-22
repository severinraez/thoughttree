// Sorting: a click on a column's header in a table of a memo's text sorts the
// table by that column, ascending, then descending, and then puts it back in
// the order it is written in. A column without a header can't be sorted, and so
// neither can a table without any.
//
// Which tables are sorted is forgotten when the page is left. The text is
// data-live: live.ts calls prepareSorting on a fetched page too, so that its tables
// are sorted in the same way and the text compares equal.

interface Order {
  column: number;
  down: boolean;
}

// The tables sorted, by the memo's ID and the table's key.
const orders = new Map<string, Order>();
const orderKey = (memo: Element, table: HTMLElement) => `${memo.id} ${table.dataset.sortKey}`;

// prepareSorting makes the tables in the memo texts of the page sortable, and
// sorts those that are.
export function prepareSorting(doc: Document): void {
  for (const content of doc.querySelectorAll<HTMLElement>("[data-memo] [data-content]")) {
    const memo = content.closest("[data-memo]")!;
    const seen = new Map<string, number>();
    for (const table of content.querySelectorAll("table")) {
      // A table is known by its head, and how many with the same come before it.
      const head = table.tHead?.textContent?.trim().replace(/\s+/g, " ") ?? "";
      if (!head) continue;
      const n = seen.get(head) ?? 0;
      seen.set(head, n + 1);
      table.dataset.sortKey = `${head} ${n}`;
      sort(table, orders.get(orderKey(memo, table)));
    }
  }
}

const headersOf = (table: HTMLTableElement) => [...(table.tHead?.rows[0]?.cells ?? [])];

// sort puts the rows of the table in the order, or in that of the text. While it
// is sorted, data-row on each row is its place in the text.
function sort(table: HTMLTableElement, order: Order | undefined): void {
  headersOf(table).forEach((th, i) => {
    if (!th.textContent?.trim()) return;
    const by = order?.column === i ? order : undefined;
    th.dataset.sort = "";
    th.tabIndex = 0;
    th.title = !by ? "Sort ascending" : by.down ? "Back to the original order" : "Sort descending";
    th.setAttribute("aria-sort", !by ? "none" : by.down ? "descending" : "ascending");
  });
  const body = table.tBodies[0];
  if (!body) return;
  const now = [...body.rows];
  const rows = [...now];
  if (now[0]?.dataset.row !== undefined) rows.sort((a, b) => Number(a.dataset.row) - Number(b.dataset.row));
  rows.forEach((row, i) => (order ? (row.dataset.row = String(i)) : row.removeAttribute("data-row")));
  const sorted = order ? sortRows(rows, order) : rows;
  if (sorted.every((row, i) => row === now[i])) return;
  // Each row goes where another was: the space between them stays, or the text
  // would not compare equal with that of a fetched page.
  const places = now.map((row) => {
    const place = row.ownerDocument.createComment("");
    row.replaceWith(place);
    return place;
  });
  places.forEach((place, i) => place.replaceWith(sorted[i]!));
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

// sortRows returns the rows in the order. Rows with the same value stay in the
// order they are in, and those without one come last, whatever the direction.
function sortRows(rows: HTMLTableRowElement[], { column, down }: Order): HTMLTableRowElement[] {
  const texts = rows.map((row) => row.cells[column]?.textContent?.trim().replace(/\s+/g, " ") ?? "");
  const filled = texts.filter((t) => !isBlank(t));
  const compare = comparer(filled);
  const items = rows.map((row, i) => ({ row, text: texts[i]!, blank: isBlank(texts[i]!) }));
  items.sort((a, b) => {
    if (a.blank || b.blank) return Number(a.blank) - Number(b.blank);
    return down ? compare(b.text, a.text) : compare(a.text, b.text);
  });
  return items.map((item) => item.row);
}

const isBlank = (text: string) => /^(?:[-–—]?|n\/a)$/i.test(text);

// comparer returns how to compare the values of a column: as numbers if all are,
// with the same unit, as dates if all are written like 31.12.2026, or else as text,
// in which numbers count as such, which also suits dates like 2026-12-31.
function comparer(texts: string[]): (a: string, b: string) => number {
  const numbers = new Map(texts.map((t) => [t, parseNumber(t)]));
  const units = new Set([...numbers.values()].map((n) => n?.unit));
  if (units.size === 1 && !units.has(undefined)) return (a, b) => numbers.get(a)!.value - numbers.get(b)!.value;
  const days = new Map(texts.map((t) => [t, parseDay(t)]));
  if (![...days.values()].includes(undefined)) return (a, b) => days.get(a)! - days.get(b)!;
  return (a, b) => collator.compare(a, b);
}

function parseDay(text: string): number | undefined {
  const m = /^(\d{1,2})\.\s?(\d{1,2})\.\s?(\d{4})$/.exec(text);
  return m ? Number(m[3]) * 10_000 + Number(m[2]) * 100 + Number(m[1]) : undefined;
}

// parseNumber reads a number with the words or signs before and after it, its
// unit: 1,250,000 or 1'250'000, CHF 12.50, -3 %. With only one comma or point in it,
// a comma before three digits separates thousands, and all else is decimal.
function parseNumber(text: string): { value: number; unit: string } | undefined {
  const m = /^([-+−]?)([^\d\s.,+−-]*) ?([-+−]?)(\d[\d.,'’ ]*|[.,]\d+)([^\d]*)$/.exec(text);
  if (!m) return undefined;
  let digits = m[4]!.trim();
  // Groups of three digits, all with the same separator, and then decimals.
  if (/^\d{1,3}(?:([,.'’ ])\d{3})(?:\1\d{3})*(?:(?!\1)[.,]\d+)?$/.test(digits) && !/^\d+\.\d{3}$/.test(digits)) {
    const separator = /[^\d]/.exec(digits)![0];
    digits = digits.replaceAll(separator, "");
  }
  digits = digits.replace(",", ".");
  if (!/^\d*\.?\d+$/.test(digits)) return undefined; // for example a version, 1.2.3
  const sign = /[-−]/.test(m[1]! + m[3]!) ? -1 : 1;
  return { value: sign * Number(digits), unit: `${m[2]} ${m[5]!.trim()}` };
}

// stripSorting puts the tables in a copy of a memo's text in the order of the text.
export function stripSorting(copy: ParentNode): void {
  for (const table of copy.querySelectorAll<HTMLTableElement>("table[data-sort-key]")) {
    sort(table, undefined);
    table.removeAttribute("data-sort-key");
    for (const th of headersOf(table)) {
      for (const name of ["data-sort", "tabindex", "title", "aria-sort"]) th.removeAttribute(name);
    }
  }
}

// next sorts the table by the header's column in the next way. A table is in the
// memo a second time while it is enlarged (live.ts): both are sorted.
function next(th: HTMLTableCellElement): void {
  const table = th.closest("table");
  const memo = th.closest("[data-memo]");
  if (!table || !memo) return;
  const key = orderKey(memo, table);
  const column = th.cellIndex;
  const now = orders.get(key);
  if (now?.column !== column) orders.set(key, { column, down: false });
  else if (!now.down) orders.set(key, { column, down: true });
  else orders.delete(key);
  for (const t of memo.querySelectorAll<HTMLTableElement>("table[data-sort-key]")) {
    if (t.dataset.sortKey === table.dataset.sortKey) sort(t, orders.get(key));
  }
}

const headerAt = (target: EventTarget | null) =>
  target instanceof Element && !target.closest("a, button") ? target.closest<HTMLTableCellElement>("th[data-sort]") : null;

document.addEventListener("click", (e) => {
  const th = headerAt(e.target);
  if (!th || e.button !== 0) return;
  const selection = getSelection();
  if (selection && !selection.isCollapsed && selection.containsNode(th, true)) return; // the user is selecting text
  next(th);
});
// A second click soon after the first would select a word, and not sort.
document.addEventListener("mousedown", (e) => {
  if (e.detail > 1 && headerAt(e.target)) e.preventDefault();
});
document.addEventListener("keydown", (e) => {
  if ((e.key !== "Enter" && e.key !== " ") || e.ctrlKey || e.metaKey || e.altKey) return;
  if (!(e.target instanceof HTMLTableCellElement) || !e.target.matches("th[data-sort]")) return;
  e.preventDefault(); // Space scrolls
  next(e.target);
});
