// Links to a chapter, of the same memo (chapter.go) or another one (memoref.go): while one is hovered or has
// the keyboard's focus, the chapter has a border around it: its heading and what
// follows it up to the next heading of the same or a higher level, and its entry
// in the contents has one. A click on the link goes there (live.ts), where the border
// stays for a moment.
//
// The text can move while the border shows, for example when the columns get
// shorter because the composer below them grows. So follow draws the border
// again whenever the chapter is no longer where it was.
//
// While the chapter of a link pointed at is in columns out of view, the triangle
// (data-cols-more) on that side of the text is marked too.
//
// Pointing at the chip of a memo (memoref.go, trail.ts) gives the card of that
// memo an outline (data-pointed), also if the chip is of a chapter.
//
// The memo's text is data-live, so live.ts calls prepareChapters on the fetched
// page too, as it does for folds: the highlight does not make a memo differ.

import { activePane, areaOf, isArea, memoOf, paneOf } from "./area.js";
import { nextOf, previousOf } from "./keep.js";

// What a link leads to: a memo, or the chapter with the slug in it. Only a chip
// gives the memo an outline. In a split memo, a link to a chapter of its own leads to
// one in its own area: right tells which. Others lead to the area used last.
type Target = { memo: string; slug?: string; chip?: boolean; right?: boolean };

let pointed: Target | undefined; // by the pointer or the focus
let reached: Target | undefined; // by a click, for a moment
let leaving: number | undefined;
let clicked: Target | undefined; // the one gone to last, until the pointer leaves its links
let following: number | undefined;

const same = (a?: Target, b?: Target) => a?.memo === b?.memo && a?.slug === b?.slug && (a?.right ?? b?.right) === (b?.right ?? a?.right);

const level = (el: Element) => (/^H[1-6]$/.test(el.tagName) ? Number(el.tagName[1]) : 7);

// headingOf returns the heading with the slug in the memo's text.
export function headingOf(memo: ParentNode, slug: string): HTMLElement | null {
  return memo.querySelector<HTMLElement>(`[data-content] [data-chapter="${CSS.escape(slug)}"]`);
}

// shownHeading returns the heading of the chapter that has the border, if it is
// in root, a document or a memo. A fetched page is not split.
function shownHeading(root: Document | HTMLElement): HTMLElement | null {
  const { memo: id, slug, right } = reached ?? pointed ?? {};
  if (!id || !slug) return null;
  const memo = root instanceof Document ? root.getElementById(id) : root.id === id ? root : null;
  if (!memo) return null;
  if (root instanceof Document && root !== document) {
    const shown = shownHeading(document);
    if (shown && isArea(paneOf(shown)!)) return null;
  }
  const area = areaOf(memo);
  if (right === undefined) return headingOf(activePane(memo), slug);
  return right ? area && headingOf(area, slug) : headingOf(memo, slug);
}

const boxesSelector = "[data-chapter-boxes]";

// prepareChapters puts the border around the chapter in root, a document or a
// memo, and marks its entry in the contents, and nothing else there.
export function prepareChapters(root: Document | HTMLElement): void {
  const heading = shownHeading(root);
  for (const old of root.querySelectorAll(boxesSelector)) {
    if (old.parentElement !== heading?.closest("[data-content]")) old.remove();
  }
  if (!(reached ?? pointed)?.slug) lightArrow();
  const pane = paneOf(heading);
  if (heading) {
    const content = heading.closest<HTMLElement>("[data-content]")!;
    if (heading.ownerDocument === document) {
      draw(heading, content);
      following ??= requestAnimationFrame(follow);
    } else {
      // The fetched page is not laid out: it gets the boxes there are. If its
      // text differs, live.ts lays the memo out again, which draws them anew.
      const boxes = document.getElementById(memoOf(pane!).id)?.querySelector(boxesSelector)?.cloneNode(true);
      if (boxes) content.append(boxes);
    }
  }
  for (const entry of root.querySelectorAll<HTMLElement>("[data-toc-entry]")) {
    const here = !!pane && paneOf(entry) === pane && entry.dataset.tocChapter === heading!.dataset.chapter;
    entry.toggleAttribute("data-chapter-lit", here);
  }
}

// follow keeps the border around the chapter in every frame while it shows.
function follow(): void {
  following = undefined;
  const heading = shownHeading(document);
  if (!heading) return;
  draw(heading, heading.closest<HTMLElement>("[data-content]")!);
  following = requestAnimationFrame(follow);
}

interface Column {
  left: number;
  top: number;
  bottom: number;
  right: number;
}

// columnsOf returns where the chapter is in the window, for each column of the
// text that it is in; none if it is in a collapsed section.
function columnsOf(heading: HTMLElement): Column[] {
  const columns: Column[] = [];
  let el: Element | null = heading;
  do {
    for (const r of el.getClientRects()) {
      if (r.height === 0) continue;
      const last = columns.at(-1);
      // A wide table (table.ts) starts left of the text, which is in one column then.
      if (last && (Math.abs(last.left - r.left) < 2 || el.matches("[data-table]"))) {
        last.top = Math.min(last.top, r.top);
        last.bottom = Math.max(last.bottom, r.bottom);
      } else {
        columns.push({ left: r.left, top: r.top, right: r.right, bottom: r.bottom });
      }
    }
    el = nextOf(el);
  } while (el && level(el) > level(heading) && !el.matches(boxesSelector));
  return columns;
}

// sectionOf returns the collapsed heading in view that hides the heading.
function sectionOf(heading: HTMLElement): HTMLElement {
  let el: Element | null = heading;
  while (el && (el.getClientRects().length === 0 || level(el) === 7)) el = previousOf(el);
  return el instanceof HTMLElement ? el : heading;
}

// chapterInView reports whether some of the chapter is in view in the memo's body.
export function chapterInView(heading: HTMLElement, body: HTMLElement): boolean {
  const text = heading.closest("[data-content]")!.getBoundingClientRect();
  const view = body.getBoundingClientRect();
  return columnsOf(heading).some(
    (c) =>
      c.bottom > view.top && c.top < view.bottom && c.right > Math.max(view.left, text.left) && c.left < Math.min(view.right, text.right),
  );
}

// lightArrow marks the triangle on the side of the text where the columns are,
// if none of them is in view, and unmarks all others. A click on the link goes
// to the start of the chapter, so that is what counts.
function lightArrow(content?: HTMLElement, columns: Column[] = []): void {
  let lit: Element | null | undefined;
  if (content && pointed && !reached && columns.length > 0) {
    const view = content.getBoundingClientRect();
    if (!columns.some((c) => c.right > view.left && c.left < view.right)) {
      const side = columns[0]!.left < view.left ? "left" : "right";
      lit = paneOf(content)?.querySelector(`:scope > [data-cols-more="${side}"]`);
    }
  }
  for (const other of document.querySelectorAll("[data-cols-more][data-chapter-lit]")) {
    if (other !== lit) other.removeAttribute("data-chapter-lit");
  }
  lit?.toggleAttribute("data-chapter-lit", true);
}

// draw puts a box around the chapter for each column of the text that it is
// in, in an element at the end of the text. Boxes already right are left alone.
function draw(heading: HTMLElement, content: HTMLElement): void {
  let boxes = content.querySelector<HTMLElement>(`:scope > ${boxesSelector}`);
  if (!boxes) {
    boxes = document.createElement("div");
    boxes.setAttribute("data-chapter-boxes", "");
    content.append(boxes);
  }
  const scale = content.getBoundingClientRect().width / content.offsetWidth || 1; // the canvas may be zoomed
  // Code and tables may be wider than the text: the box is as wide as the heading.
  const width = Number.parseFloat(getComputedStyle(heading).width);

  const columns = columnsOf(heading);
  lightArrow(content, columns.length > 0 ? columns : columnsOf(sectionOf(heading)));

  // Measured with the element in place, as the boxes are placed from its corner.
  const origin = boxes.getBoundingClientRect();
  const pad = 10; // above and below the text, with the border
  // Left and right. In a maximised memo the next column starts 8px outside
  // the view: the border of a chapter there must not reach into it.
  const side = 7;
  const next = columns.map((c, i) => {
    const box = document.createElement("div");
    const continued = i > 0;
    const goesOn = i < columns.length - 1;
    box.toggleAttribute("data-continued", continued);
    box.toggleAttribute("data-goes-on", goesOn);
    const top = (c.top - origin.top) / scale - (continued ? 0 : pad);
    const bottom = (c.bottom - origin.top) / scale + (goesOn ? 0 : pad);
    // Rounded, so that they compare equal while the text scrolls.
    Object.assign(box.style, {
      left: `${Math.round((c.left - origin.left) / scale - side)}px`,
      top: `${Math.round(top)}px`,
      width: `${Math.round(width + 2 * side)}px`,
      height: `${Math.round(bottom - top)}px`,
    });
    return box;
  });
  if (next.length !== boxes.children.length || next.some((box, i) => !box.isEqualNode(boxes.children[i]!))) {
    boxes.replaceChildren(...next);
  }
}

// flashChapter highlights the chapter that a click on a link went to.
export function flashChapter(pane: HTMLElement, slug: string): void {
  reached = clicked = { memo: memoOf(pane).id, slug, right: isArea(pane) };
  pointed = undefined; // the border goes, even if the pointer rests on the link
  outlineMemo();
  prepareChapters(document);
  clearTimeout(leaving);
  leaving = window.setTimeout(() => {
    reached = undefined;
    prepareChapters(document);
  }, 1600);
}

// outlineMemo marks the card of the memo whose chip is pointed at, and no other.
function outlineMemo(): void {
  const memo = pointed?.chip ? document.getElementById(pointed.memo) : null;
  for (const other of document.querySelectorAll("[data-pointed]")) {
    if (other !== memo) other.removeAttribute("data-pointed");
  }
  if (memo?.matches("[data-memo]")) memo.toggleAttribute("data-pointed", true);
}

// targetAt returns what the chip, or the link to a chapter, at the target leads
// to. Both parts of a chip count, also the one that copies the ID.
function targetAt(target: EventTarget | null): Target | undefined {
  const chip = target instanceof Element ? target.closest<HTMLElement>(".memo-chip") : null;
  const chipMemo = chip?.dataset.chipMemo ?? chip?.querySelector<HTMLElement>("[data-copy-memo]")?.dataset.copyMemo;
  if (chipMemo) {
    return { memo: chipMemo, slug: chip!.querySelector<HTMLElement>("[data-to-chapter]")?.dataset.toChapter, chip: true };
  }
  const link = target instanceof Element ? target.closest<HTMLElement>("a[data-to-chapter]") : null;
  const pane = link && paneOf(link);
  const memo = link && (link.dataset.jump ?? (pane && memoOf(pane).id));
  return link && memo ? { memo, slug: link.dataset.toChapter!, right: link.dataset.jump || !pane ? undefined : isArea(pane) } : undefined;
}

function point(next: Target | undefined): void {
  if (same(next, pointed)) return;
  pointed = next;
  outlineMemo();
  prepareChapters(document);
}

// Only a pointer that moves points at a link. When the text scrolls or changes
// under one at rest, the browser reports whatever is there now as hovered: that
// ends the border of a link no longer there, but starts none.
let x: number | undefined;
let y: number | undefined;
function hover(e: PointerEvent): void {
  if (e.pointerType === "touch") return; // a touch is a click, not a hover
  const rests = e.clientX === x && e.clientY === y;
  x = e.clientX;
  y = e.clientY;
  const next = targetAt(e.target);
  if (!same(next, clicked)) clicked = undefined;
  if (same(next, pointed)) return;
  point(rests || clicked ? undefined : next);
}
document.addEventListener("pointerover", hover);
document.addEventListener("pointermove", hover, { passive: true });
document.documentElement.addEventListener("pointerleave", () => point(undefined));
document.addEventListener("focusin", (e) => {
  if (e.target instanceof Element && e.target.matches(":focus-visible")) point(targetAt(e.target));
});
document.addEventListener("focusout", () => point(undefined));
// A click on a chip goes to the memo, which flashes: the outline goes, until the
// pointer has left the chip. The part that copies the ID goes nowhere.
document.addEventListener("click", (e) => {
  if (!pointed?.chip || !(e.target instanceof Element) || !e.target.closest(".memo-ref")) return;
  clicked = pointed;
  point(undefined);
});
