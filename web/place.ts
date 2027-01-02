// Place: what the user is reading in a memo stays where it is when something
// moves the text: an update that changes the text, questions above it, a
// diagram drawn or an image loaded, a new layout of columns and tables, a
// composer that grows, a memo or window that changes its size.
//
// A scroll position alone does not do that, as it says how much is above or left
// of the view, not what is in it. So whenever a memo is scrolled, the first
// text in view is noted, and live.ts has it put back after each such
// change. The browser's own scroll anchoring does not help here: updates
// replace the text as a whole, and it knows nothing of columns.
//
// A memo at the start of its text stays there.

import { paneOf } from "./area.js";
import { edge, restsAt, step } from "./columns.js";

// What counts as one piece of the text. Those inside another belong to it.
const blockSelector = "p, h1, h2, h3, h4, h5, h6, li, tr, pre, img, figure";

// A point is where a block starts, or with an offset, that character of its text.
interface Point {
  block: Element;
  offset?: number;
}

interface Place {
  // The scroll position it was noted at, or that putting it back led to.
  top: number;
  left: number;
  // Flowing columns: the first text in view, and how far right of the start of
  // the view its column is.
  column?: { point: Point; x: number };
  // Scrolled down: the first thing in view, and how far below the top of the view
  // it is. For flowing columns, this is the end of the text (no point), or what is below it.
  row?: { point?: Point; y: number };
}

// By memo, or the right area of one that is split (area.ts). The functions take
// either as the memo.
const places = new WeakMap<Element, Place>();
const topMargin = 12; // above text that was in columns, or is under a heading now collapsed

// flowing reports whether the memo's text is in columns that scroll sideways.
export const flowing = (memo: Element) => memo.matches("[data-cols-flow]:not([data-columns-off])");

function partsOf(memo: Element): { content: HTMLElement; body: HTMLElement } | undefined {
  const content = memo.querySelector<HTMLElement>("[data-content]");
  const body = content?.parentElement?.closest<HTMLElement>("[data-scroll]");
  return content && body ? { content, body } : undefined;
}

// scaleOf returns by how much the element is enlarged: the canvas may be zoomed.
const scaleOf = (el: HTMLElement) => el.getBoundingClientRect().width / el.offsetWidth || 1;

function* textsOf(block: Element): Generator<Text> {
  const walker = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) yield walker.currentNode as Text;
}

const range = document.createRange();

// rectFrom returns where the text of the node from the offset on starts.
function rectFrom(node: Text, offset: number): DOMRect | undefined {
  range.setStart(node, offset);
  range.setEnd(node, node.length);
  return range.getClientRects()[0];
}

// rectOf returns where the point is in the window, or undefined if it is not shown.
function rectOf({ block, offset }: Point): DOMRect | undefined {
  if (offset !== undefined) {
    let left = offset;
    for (const node of textsOf(block)) {
      if (left < node.length) return rectFrom(node, left) ?? block.getClientRects()[0];
      left -= node.length;
    }
  }
  return block.getClientRects()[0];
}

type Before = (r: DOMRect) => boolean;

// firstFrom returns the first block in root that is not all before the view, and
// the place in it where the view starts.
function firstFrom(root: Element, before: Before): Point | undefined {
  for (const child of root.children) {
    if (child.matches("thead")) continue; // it stays in view while the table scrolls
    const rects = [...child.getClientRects()];
    if (rects.every(before)) continue; // also if it is hidden
    if (!child.matches(blockSelector)) {
      const inner = firstFrom(child, before);
      if (inner) return inner;
    } else if (before(rects[0]!)) {
      return { block: child, offset: firstCharacter(child, before) };
    } else {
      return { block: child };
    }
  }
  return undefined;
}

function firstCharacter(block: Element, before: Before): number | undefined {
  let start = 0;
  for (const node of textsOf(block)) {
    range.selectNodeContents(node);
    if (node.data.trim() !== "" && ![...range.getClientRects()].every(before)) {
      let [low, high] = [0, node.length - 1];
      while (low < high) {
        const middle = (low + high) >> 1;
        const r = rectFrom(node, middle);
        if (r && before(r)) low = middle + 1;
        else high = middle;
      }
      return start + low;
    }
    start += node.length;
  }
  return undefined;
}

// columnAt returns the scroll position at which the column with r is the first.
function columnAt(content: HTMLElement, r: DOMRect): number {
  const x = (r.left - content.getBoundingClientRect().left) / scaleOf(content) + content.scrollLeft;
  const by = step(content);
  return Math.floor((x - Number.parseFloat(getComputedStyle(content).paddingLeft) + 1) / by) * by;
}

const near = (a: number, b: number) => Math.abs(a - b) <= 1;

// note notes the place in the memo, unless it is still scrolled to where it was
// put back: then the text noted before counts, so that columns that get lower and
// higher again end where they began.
function note(memo: Element): void {
  const p = partsOf(memo);
  if (!p) return;
  const { content, body } = p;
  const [top, left] = [body.scrollTop, content.scrollLeft];
  const old = places.get(memo);
  if (old && near(old.top, top) && near(old.left, left)) return;
  const place: Place = { top, left };
  places.set(memo, place);
  const flow = flowing(memo);
  if (flow && left > 1) {
    const start = content.getBoundingClientRect().left + 1;
    const point = firstFrom(content, (r) => r.right <= start);
    const r = point && rectOf(point);
    if (point && r) place.column = { point, x: columnAt(content, r) - left };
  }
  if (top > 1) {
    const start = body.getBoundingClientRect().top;
    const end = content.getBoundingClientRect().bottom;
    const point = flow && end > start ? undefined : firstFrom(body, (r) => r.bottom <= start + 1);
    const y = point ? rectOf(point)?.top : flow ? end : undefined;
    if (y !== undefined) place.row = { point, y: (y - start) / scaleOf(body) };
  }
}

// forgetPlace is for when the memo is on its way to elsewhere.
export function forgetPlace(memo: Element): void {
  places.delete(memo);
}

// keepPlace puts the text noted back to where it was in the view. If the text went
// into columns or out of them since, it is in view again.
export function keepPlace(memo: Element): void {
  const place = places.get(memo);
  const p = partsOf(memo);
  if (!place || !p || (!place.column && !place.row)) return;
  const { content, body } = p;
  const flow = flowing(memo);
  const { column, row } = place;
  const inText = row?.point && content.contains(row.point.block);
  const text = column ?? (inText ? { point: row!.point!, x: 0 } : undefined);

  if (flow && text && near(restsAt(content), content.scrollLeft)) {
    const r = shown(text.point, content)?.r;
    const to = r && columnAt(content, r) - text.x;
    if (to !== undefined && !near(to, content.scrollLeft)) content.scrollTo({ left: edge(content, to), behavior: "instant" });
  }
  const view = body.getBoundingClientRect().top;
  const scrollBy = (y: number, to: number) => {
    const by = (y - view) / scaleOf(body) - to;
    if (Math.abs(by) >= 0.5) body.scrollTo({ top: body.scrollTop + by, behavior: "instant" });
  };
  if (flow && inText) {
    body.scrollTo({ top: 0, behavior: "instant" });
  } else if (row?.point) {
    const at = shown(row.point, body);
    if (at) scrollBy(at.r.top, at.exact ? row.y : topMargin);
  } else if (flow && row) {
    scrollBy(content.getBoundingClientRect().bottom, row.y);
  } else if (!flow && column) {
    const at = shown(column.point, body);
    if (at) scrollBy(at.r.top, topMargin);
  }
  place.top = body.scrollTop;
  place.left = content.scrollLeft;
}

// shown returns where the point is, or if it is in a collapsed chapter, the last
// block before it that shows. It returns undefined if the block is gone.
function shown(point: Point, root: Element): { r: DOMRect; exact: boolean } | undefined {
  if (!root.contains(point.block)) return undefined;
  const r = rectOf(point);
  if (r) return { r, exact: true };
  const all = blocksOf(root);
  for (let i = all.indexOf(point.block) - 1; i >= 0; i--) {
    const before = all[i]!.getClientRects()[0];
    if (before) return { r: before, exact: false };
  }
  return undefined;
}

const blocksOf = (root: Element) =>
  [...root.querySelectorAll(blockSelector)].filter((el) => !el.parentElement!.closest(`thead, ${blockSelector}`));

// movePlace finds the text noted for the memo again in next, which is about to
// replace old, the element of the memo with its text. If that text is no longer
// there, it notes the nearest that is, where it is now.
export function movePlace(memo: Element, old: Element, next: Element): void {
  const place = places.get(memo);
  if (!place) return;
  if (![place.column, place.row].some((at) => at?.point && old.contains(at.point.block))) return;
  const [blocks, others] = [blocksOf(old), blocksOf(next)];
  const pairs = pair(blocks.map(keyOf), others.map(keyOf));
  const { content, body } = partsOf(memo)!;
  const { column, row } = place;
  if (column && !move(column.point, (r, was) => (column.x += columnAt(content, r) - columnAt(content, was)))) {
    place.column = undefined;
  }
  if (row?.point && !move(row.point, (r, was) => (row.y += (r.top - was.top) / scaleOf(body)))) place.row = undefined;

  // move changes the point to one in next. moved gets where the block now noted
  // and the point were, if it is another block.
  function move(point: Point, moved: (r: DOMRect, was: DOMRect) => void): boolean {
    const i = blocks.indexOf(point.block);
    if (i < 0) return false;
    const same = pairs[i];
    if (same !== undefined) {
      point.block = others[same]!;
      return true;
    }
    // Changed a little: between the same neighbours, with much of its text.
    const edited = others[pairs[i - 1] !== undefined ? pairs[i - 1]! + 1 : (pairs[i + 1] ?? 0) - 1];
    if (edited && edited.tagName === point.block.tagName) {
      const offset = offsetIn(point.block.textContent ?? "", edited.textContent ?? "", point.offset ?? 0);
      if (offset !== undefined) {
        point.block = edited;
        if (point.offset !== undefined) point.offset = offset;
        return true;
      }
    }
    const was = rectOf(point);
    for (let d = 1; d < blocks.length; d++) {
      for (const j of [i + d, i - d]) {
        const r = pairs[j] === undefined ? undefined : blocks[j]!.getClientRects()[0];
        if (!was || !r) continue;
        moved(r, was);
        point.block = others[pairs[j]!]!;
        point.offset = undefined;
        return true;
      }
    }
    return false;
  }
}

// copyPlace has the pane to show what from shows, once it is laid out. Both have
// the same text (split.ts).
export function copyPlace(from: Element, to: Element): void {
  const [p, q] = [partsOf(from), partsOf(to)];
  if (!p || !q) return;
  places.delete(to);
  q.body.scrollTo({ top: 0, behavior: "instant" });
  q.content.scrollTo({ left: 0, behavior: "instant" });
  note(from); // it may have been scrolled just now
  const place = places.get(from);
  if (!place) return;
  const [blocks, others] = [blocksOf(p.body), blocksOf(q.body)];
  const there = (point: Point): Point | undefined => {
    const block = others[blocks.indexOf(point.block)];
    return block && { ...point, block };
  };
  const copy: Place = { top: 0, left: 0 };
  const column = place.column && there(place.column.point);
  if (place.column && column) copy.column = { ...place.column, point: column };
  const row = place.row?.point && there(place.row.point);
  if (place.row && (row || !place.row.point)) copy.row = { ...place.row, point: row };
  places.set(to, copy);
}

const keyOf = (block: Element) => {
  const img = block.matches("img") ? block : block.querySelector("img");
  return `${block.tagName} ${block.textContent?.trim()} ${img?.getAttribute("src") ?? ""}`;
};

// pair returns for each block of a text its index in the changed text: the same
// from the start and from the end up to the first difference, and between those
// by what they say.
function pair(old: string[], next: string[]): (number | undefined)[] {
  const pairs: (number | undefined)[] = new Array(old.length).fill(undefined);
  const { start, end } = common(old, next);
  for (let i = 0; i < start; i++) pairs[i] = i;
  for (let i = 1; i <= end; i++) pairs[old.length - i] = next.length - i;
  const free = new Map<string, number[]>();
  for (let i = start; i < next.length - end; i++) free.set(next[i]!, [...(free.get(next[i]!) ?? []), i]);
  for (let i = start; i < old.length - end; i++) pairs[i] = free.get(old[i]!)?.shift();
  return pairs;
}

// common returns how much of a and b is the same at the start, and after that at
// the end.
function common(a: ArrayLike<string>, b: ArrayLike<string>): { start: number; end: number } {
  const most = Math.min(a.length, b.length);
  let start = 0;
  while (start < most && a[start] === b[start]) start++;
  let end = 0;
  while (end < most - start && a[a.length - 1 - end] === b[b.length - 1 - end]) end++;
  return { start, end };
}

// offsetIn returns where the character of the text is in the edited one, or
// undefined if less than half of the text is still the same.
function offsetIn(text: string, edited: string, offset: number): number | undefined {
  const { start, end } = common(text, edited);
  if (2 * (start + end) < text.length) return undefined;
  if (offset < start) return offset;
  if (offset >= text.length - end) return offset + edited.length - text.length;
  return Math.min(start, edited.length - 1);
}

// Scroll events do not bubble. Both the text and the body around it scroll.
document.addEventListener(
  "scroll",
  (e) => {
    if (!(e.target instanceof Element) || !e.target.matches("[data-scroll]")) return;
    const memo = paneOf(e.target);
    if (memo) note(memo);
  },
  { capture: true, passive: true },
);
