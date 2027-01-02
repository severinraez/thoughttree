// Wide tables: while a memo's text is in a single column, a table that would
// like to be wider than it is put in a box of its own (data-table). It is as
// wide as the table without wrapping, up to the width of the memo, and placed
// like the other wide parts (input.css). In a maximised memo the
// user can change the width with the ruler at the right edge of the box. It is
// kept in the browser, by the memo and the table's head. A table that is still
// wider than its box scrolls sideways in it, with a scrollbar that stays in view
// at the bottom of the memo (data-table-bar).
//
// The head of a table sticks to the top of the memo (input.css), but not in a
// table that scrolls sideways, as a box that scrolls one way holds it in both.
// There it is moved while the memo scrolls (placeHeads).
//
// live.ts lays the tables out with the rest of the memo, and puts those of a
// fetched page in the same boxes, so that the text compares equal. In columns,
// and in lists and quotes, tables have no box.

import { elementsOf } from "./keep.js";

const margin = 16; // on either side of the widest box; the ruler is in it
const keyStep = 40; // by how much an arrow key changes the width
const whole = 1e6; // stored for a table as wide as the memo, whatever its size

interface Table {
  table: HTMLTableElement;
  key: string; // its head, and how many tables with the same come before it
  most: number; // how wide it is without wrapping
  least: boolean; // it cannot be as narrow as the text
}

// The widths chosen in all ideas, the one changed last at the end, by the page, the
// memo's ID and the table's key. The browser keeps this many; the oldest go first.
const remembered = 100;
const storageKey = "table-widths";
let widths = load() ?? new Map<string, number>();

const widthKey = (memo: HTMLElement, key: string) => `${location.pathname}:${memo.id}:${key}`;

// load returns the widths stored, or undefined if storage is off.
function load(): Map<string, number> | undefined {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "[]");
    const pairs = Array.isArray(stored) ? stored : [];
    return new Map(pairs.filter((p): p is [string, number] => typeof p?.[0] === "string" && typeof p[1] === "number"));
  } catch {
    return undefined;
  }
}

// remember stores the width, or forgets the one stored.
function remember(key: string, width: number | undefined): void {
  widths = load() ?? widths; // another tab may have stored some since
  widths.delete(key); // so that it goes to the end
  if (width !== undefined) widths.set(key, width);
  for (const oldest of widths.keys()) {
    if (widths.size <= remembered) break;
    widths.delete(oldest);
  }
  try {
    localStorage.setItem(storageKey, JSON.stringify([...widths]));
  } catch {
    // Storage is off or full: the widths last until the page is left.
  }
}

// tablesOf returns the tables at the top level of the text, in a box or not.
const tablesOf = (content: Element) =>
  elementsOf(content)
    .map((el) => (el.matches("[data-table]") ? el.querySelector(":scope > [data-table-scroll] > table") : el))
    .filter((el) => el instanceof Element && el.matches("table")) as HTMLTableElement[];
const boxOf = (table: Element) => table.closest<HTMLElement>("[data-table]");
const part = (box: Element, name: string) => box.querySelector<HTMLElement>(`:scope > [${name}]`)!;

// wideTables returns the tables of the text that are wider than it without
// wrapping.
// The text must be in a single column.
export function wideTables(content: HTMLElement): Table[] {
  const text = textWidth(content);
  const seen = new Map<string, number>();
  const wide: Table[] = [];
  for (const table of tablesOf(content)) {
    const head = table.rows[0]?.textContent?.trim().replace(/\s+/g, " ") ?? "";
    const n = seen.get(head) ?? 0;
    seen.set(head, n + 1);
    // One under a collapsed heading (fold.ts) counts too, so that collapsing it
    // does not put the memo in columns. It has a size only while it is shown.
    const top = boxOf(table) ?? table;
    const hidden = top.hidden;
    top.hidden = false;
    const most = measure(table, "max-content") + 1; // it is rounded, and must not wrap
    if (most > text + 1) wide.push({ table, key: `${head} ${n}`, most, least: measure(table, "min-content") > text + 1 });
    top.hidden = hidden;
  }
  return wide;
}

function measure(table: HTMLElement, width: string): number {
  table.style.width = width;
  const w = table.offsetWidth;
  // The table had no style, as the sanitizer lets none through, and must compare
  // equal with one that has none. Chrome leaves an empty attribute unless the
  // attribute has been read before it is removed.
  if (table.getAttribute("style") !== null) table.removeAttribute("style");
  return w;
}

function textWidth(content: HTMLElement): number {
  const style = getComputedStyle(content);
  return content.clientWidth - Number.parseFloat(style.paddingLeft) - Number.parseFloat(style.paddingRight);
}

// placeTables puts these tables of the memo's text in boxes, and takes all
// others out of theirs. body is what the text scrolls in.
export function placeTables(memo: HTMLElement, content: HTMLElement, body: HTMLElement, wide: Table[]): void {
  for (const table of tablesOf(content)) {
    const box = boxOf(table);
    if (!box || wide.some((w) => w.table === table)) continue;
    swap(box, table);
  }
  if (wide.length === 0) return;
  const text = Math.round(textWidth(content));
  const full = Math.max(text, body.clientWidth - 2 * margin);
  for (const { table, key, most } of wide) {
    let box = boxOf(table);
    if (!box) {
      box = newBox();
      swap(table, box);
      part(box, "data-table-scroll").append(table);
    }
    box.dataset.table = key;
    const ruler = part(box, "data-table-ruler");
    ruler.setAttribute("aria-valuemin", String(text));
    ruler.setAttribute("aria-valuemax", String(full));
    setWidth(box, widths.get(widthKey(memo, key)) ?? most);
  }
}

// swap puts next in the place of el, hidden if el was: fold.ts hides what is at
// the top level of the text.
function swap(el: HTMLElement, next: HTMLElement): void {
  const hidden = el.hidden;
  el.replaceWith(next);
  el.hidden = false;
  next.hidden = hidden;
}

// setWidth makes the box as wide as given, within its limits.
function setWidth(box: HTMLElement, width: number): void {
  const ruler = part(box, "data-table-ruler");
  const [min, max] = [Number(ruler.ariaValueMin), Number(ruler.ariaValueMax)];
  const w = Math.round(Math.min(max, Math.max(min, width)));
  box.style.setProperty("--table-w", `${w}px`);
  ruler.setAttribute("aria-valuenow", String(w));
  // The scrollbar is that of an element as wide as the box, with one in it as
  // wide as the table.
  const scroll = part(box, "data-table-scroll");
  const bar = part(box, "data-table-bar");
  bar.hidden = scroll.scrollWidth <= scroll.clientWidth;
  (bar.firstElementChild as HTMLElement).style.width = `${scroll.scrollWidth}px`;
  bar.scrollLeft = scroll.scrollLeft;
}

function newBox(): HTMLElement {
  const box = document.createElement("div");
  box.dataset.table = "";
  box.innerHTML = `<div data-table-scroll></div><div data-table-bar hidden><div></div></div><div data-table-ruler role="separator" aria-orientation="vertical" aria-label="Width of the table" tabindex="0" title="Drag to resize the table, double-click to reset"><span></span></div>`;
  return box;
}

// prepareTables puts the tables of a fetched page in boxes like those that the
// same tables have in this one.
export function prepareTables(doc: Document): void {
  for (const box of document.querySelectorAll<HTMLElement>("[data-memo] [data-table]")) {
    const content = box.closest("[data-content]");
    const table = box.querySelector("table");
    const next = content && doc.getElementById(content.id);
    if (!next || !table) continue;
    const other = tablesOf(next)[tablesOf(content).indexOf(table)];
    if (!other) continue;
    const copy = doc.importNode(box, true);
    swap(other, copy);
    copy.querySelector("table")!.replaceWith(other);
  }
}

// The heads moved, each by an animation that is paused at as many milliseconds as
// the head is moved by pixels. Unlike a style, it leaves the text as it is for
// comparing and copying.
const moved = new WeakMap<Element, Animation>();
const farthest = 1e6;

// placeHeads moves the heads of the tables that scroll sideways to the top of
// what is in view of them. body is what the text scrolls in.
export function placeHeads(body: HTMLElement): void {
  const heads = [...body.querySelectorAll<HTMLElement>("[data-content] thead:has(th:not(:empty))")];
  const view = body.getBoundingClientRect();
  const scale = view.width / body.offsetWidth || 1; // the canvas may be zoomed
  const offsets = heads.map((head) => {
    const table = head.closest("table")!;
    const box = table.closest<HTMLElement>("[data-table-scroll]") ?? table;
    if (getComputedStyle(box).overflowY === "visible") return 0; // it sticks by itself
    const top = Number.parseFloat(getComputedStyle(head).getPropertyValue("--head-top")) || 0; // below a pill
    const above = (view.top - box.getBoundingClientRect().top) / scale + top;
    return Math.max(0, Math.min(above, box.clientHeight - head.offsetHeight));
  });
  heads.forEach((head, i) => {
    const by = offsets[i]!;
    let move = moved.get(head);
    if (by === 0) {
      move?.cancel();
      moved.delete(head);
      return;
    }
    if (!move) {
      move = head.animate({ translate: ["0 0", `0 ${farthest}px`] }, { duration: farthest, fill: "both" });
      move.pause();
      moved.set(head, move);
    }
    move.currentTime = by;
  });
}

// keepSideScroll returns a function that scrolls the tables and code blocks in
// the memo's text, which may have been replaced since, sideways to where they
// are now.
export function keepSideScroll(root: Element): (root: Element) => void {
  const kept = ["[data-table-scroll]", "pre > code"].map((selector) => {
    return { selector, lefts: [...root.querySelectorAll(selector)].map((s) => s.scrollLeft) };
  });
  return (next) => {
    for (const { selector, lefts } of kept) {
      next.querySelectorAll(selector).forEach((s, i) => {
        if (lefts[i]) s.scrollLeft = lefts[i];
      });
    }
  };
}

// stripTables takes the tables out of their boxes in a copy of a memo's text.
export function stripTables(copy: ParentNode): void {
  for (const box of copy.querySelectorAll("[data-table]")) box.replaceWith(...box.querySelectorAll("table"));
}

// choose keeps the width that the box has now, or forgets the one chosen, and
// has live.ts lay the memo out again.
function choose(box: HTMLElement, keep: boolean): void {
  const memo = box.closest<HTMLElement>("[data-memo]");
  if (!memo) return;
  const ruler = part(box, "data-table-ruler");
  const now = Number(ruler.ariaValueNow);
  const width = now >= Number(ruler.ariaValueMax) ? whole : now;
  remember(widthKey(memo, box.dataset.table!), keep ? width : undefined);
  memo.dispatchEvent(new Event("table:resized", { bubbles: true }));
}

const rulerAt = (target: EventTarget | null) =>
  target instanceof Element ? target.closest<HTMLElement>("[data-table-ruler]") : null;

// A wide box is in the middle, so it grows on both sides: twice as much as the
// ruler moves, which stays under the pointer. While the box still grows to the
// right only, the ruler runs ahead.
document.addEventListener("pointerdown", (e) => {
  const ruler = rulerAt(e.target);
  const box = ruler && boxOf(ruler);
  if (!ruler || !box || !e.isPrimary || e.button !== 0) return;
  e.preventDefault(); // selects no text
  ruler.focus({ preventScroll: true });
  ruler.setPointerCapture(e.pointerId);
  const from = box.offsetWidth;
  let moved = false;
  const stop = new AbortController();
  const { signal } = stop;
  const move = (m: PointerEvent) => {
    if (!moved && Math.abs(m.clientX - e.clientX) < 3) return; // a click
    moved = true;
    ruler.toggleAttribute("data-dragging", true);
    setWidth(box, from + 2 * (m.clientX - e.clientX));
  };
  const end = (keep: boolean) => {
    if (signal.aborted) return;
    stop.abort();
    ruler.removeAttribute("data-dragging");
    if (!moved) return;
    if (keep) choose(box, true);
    else setWidth(box, from);
  };
  ruler.addEventListener("pointermove", move, { signal });
  ruler.addEventListener("pointerup", () => end(true), { signal });
  ruler.addEventListener("lostpointercapture", () => end(false), { signal });
  // Escape cancels, and does not shrink the memo.
  window.addEventListener(
    "keydown",
    (k) => {
      if (k.key !== "Escape") return;
      k.stopPropagation();
      end(false);
    },
    { capture: true, signal },
  );
});

document.addEventListener("dblclick", (e) => {
  const ruler = rulerAt(e.target);
  if (ruler) choose(boxOf(ruler)!, false);
});

document.addEventListener("keydown", (e) => {
  const ruler = rulerAt(e.target);
  if (!ruler || e.ctrlKey || e.metaKey || e.altKey) return;
  const now = Number(ruler.ariaValueNow);
  const to = { ArrowLeft: now - keyStep, ArrowRight: now + keyStep, Home: 0, End: whole }[e.key];
  if (to === undefined) return;
  e.preventDefault();
  const box = boxOf(ruler)!;
  setWidth(box, to);
  choose(box, true);
});

document.addEventListener(
  "scroll",
  (e) => {
    if (e.target instanceof HTMLElement && e.target.matches(":is([data-memo], [data-area]) > [data-scroll]")) placeHeads(e.target);
  },
  { capture: true, passive: true },
);

// The table and its scrollbar scroll together. Scroll events do not bubble.
document.addEventListener(
  "scroll",
  (e) => {
    if (!(e.target instanceof HTMLElement) || !e.target.matches("[data-table-scroll], [data-table-bar]")) return;
    const box = boxOf(e.target)!;
    const other = part(box, e.target.matches("[data-table-bar]") ? "data-table-scroll" : "data-table-bar");
    if (other.scrollLeft !== e.target.scrollLeft) other.scrollLeft = e.target.scrollLeft;
  },
  { capture: true, passive: true },
);
