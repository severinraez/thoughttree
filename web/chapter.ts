// Links to a chapter, of the same memo (chapter.go) or another one (memoref.go): while one is hovered or has
// the keyboard's focus, the chapter has a border around it: its heading and what
// follows it up to the next heading of the same or a higher level, and its entry
// in the contents has one. A click on the link goes there (live.ts), where the border
// stays for a moment.
//
// The memo's text is data-live, so live.ts calls prepareChapters on the fetched
// page too, as it does for folds: the highlight does not make a memo differ.

type Chapter = { memo: string; slug: string };

let pointed: Chapter | undefined; // by the pointer or the focus
let reached: Chapter | undefined; // by a click, for a moment
let leaving: number | undefined;

const level = (el: Element) => (/^H[1-6]$/.test(el.tagName) ? Number(el.tagName[1]) : 7);

// headingOf returns the heading with the slug in the memo's text.
export function headingOf(memo: ParentNode, slug: string): HTMLElement | null {
  return memo.querySelector<HTMLElement>(`[data-content] [data-chapter="${CSS.escape(slug)}"]`);
}

const boxesSelector = "[data-chapter-boxes]";

// prepareChapters puts the border around the chapter in root, a document or a
// memo, and marks its entry in the contents, and nothing else there.
export function prepareChapters(root: Document | HTMLElement): void {
  const at = reached ?? pointed;
  const memo = at && (root instanceof Document ? root.getElementById(at.memo) : root.id === at.memo ? root : null);
  const heading = memo && headingOf(memo, at.slug);
  // The fetched page is not laid out: it gets the boxes there are. If its
  // text differs, live.ts lays the memo out again, which draws them anew.
  const boxes =
    heading &&
    (heading.ownerDocument === document
      ? draw(heading)
      : document.getElementById(at.memo)?.querySelector(boxesSelector)?.cloneNode(true));
  for (const old of root.querySelectorAll(boxesSelector)) old.remove();
  if (boxes) heading.closest("[data-content]")!.append(boxes);
  for (const entry of root.querySelectorAll<HTMLElement>("[data-toc-entry]")) {
    const here = heading && memo.contains(entry) && entry.dataset.tocChapter === at.slug;
    entry.toggleAttribute("data-chapter-lit", !!here);
  }
}

// draw returns the element with a box around the chapter for each column of the
// text that it is in.
function draw(heading: HTMLElement): HTMLElement {
  const content = heading.closest<HTMLElement>("[data-content]")!;
  const view = content.getBoundingClientRect();
  const scale = view.width / content.offsetWidth || 1; // the canvas may be zoomed
  // Code and tables may be wider than the text: the box is as wide as the heading.
  const width = Number.parseFloat(getComputedStyle(heading).width);

  const columns: { left: number; top: number; bottom: number }[] = [];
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
        columns.push({ left: r.left, top: r.top, bottom: r.bottom });
      }
    }
    el = el.nextElementSibling;
  } while (el && level(el) > level(heading) && !el.matches(boxesSelector));

  const boxes = document.createElement("div");
  boxes.setAttribute("data-chapter-boxes", "");
  const pad = 10; // around the text, with the border; less than the memo's own
  columns.forEach((c, i) => {
    const box = document.createElement("div");
    const continued = i > 0;
    const goesOn = i < columns.length - 1;
    box.toggleAttribute("data-continued", continued);
    box.toggleAttribute("data-goes-on", goesOn);
    const top = (c.top - view.top) / scale + content.scrollTop - (continued ? 0 : pad);
    const bottom = (c.bottom - view.top) / scale + content.scrollTop + (goesOn ? 0 : pad);
    Object.assign(box.style, {
      left: `${(c.left - view.left) / scale + content.scrollLeft - pad}px`,
      top: `${top}px`,
      width: `${width + 2 * pad}px`,
      height: `${bottom - top}px`,
    });
    boxes.append(box);
  });
  return boxes;
}

// flashChapter highlights the chapter that a click on a link went to.
export function flashChapter(memo: string, slug: string): void {
  reached = { memo, slug };
  prepareChapters(document);
  clearTimeout(leaving);
  leaving = window.setTimeout(() => {
    reached = undefined;
    prepareChapters(document);
  }, 1600);
}

function point(target: EventTarget | null): void {
  const link = target instanceof Element ? target.closest<HTMLElement>("a[data-to-chapter]") : null;
  const memo = link && (link.dataset.jump ?? link.closest("[data-memo]")?.id);
  const next = link && memo ? { memo, slug: link.dataset.toChapter! } : undefined;
  if (next?.memo === pointed?.memo && next?.slug === pointed?.slug) return;
  pointed = next;
  prepareChapters(document);
}

document.addEventListener("pointerover", (e) => {
  if (e.pointerType !== "touch") point(e.target); // a touch is a click, not a hover
});
document.documentElement.addEventListener("pointerleave", () => point(null));
document.addEventListener("focusin", (e) => {
  if (e.target instanceof Element && e.target.matches(":focus-visible")) point(e.target);
});
document.addEventListener("focusout", () => point(null));
