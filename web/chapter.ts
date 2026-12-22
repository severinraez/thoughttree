// Links to a chapter of the same memo (chapter.go): while one is hovered or has
// the keyboard's focus, the chapter is highlighted: its heading and what
// follows it up to the next heading of the same or a higher level, and its entry
// in the contents. A click on the link goes there (live.ts), where the highlight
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

// prepareChapters highlights the chapter in root, a document or a memo, and
// nothing else there.
export function prepareChapters(root: Document | HTMLElement): void {
  const lit = new Set<Element>();
  const at = reached ?? pointed;
  const memo = at && (root instanceof Document ? root.getElementById(at.memo) : root.id === at.memo ? root : null);
  const heading = memo && headingOf(memo, at.slug);
  if (heading) {
    lit.add(heading);
    for (let el = heading.nextElementSibling; el && level(el) > level(heading); el = el.nextElementSibling) lit.add(el);
    for (const entry of memo.querySelectorAll<HTMLElement>("[data-toc-entry]")) {
      if (entry.dataset.tocChapter === at.slug) lit.add(entry);
    }
  }
  for (const el of root.querySelectorAll("[data-chapter-lit]")) if (!lit.has(el)) el.removeAttribute("data-chapter-lit");
  for (const el of lit) el.setAttribute("data-chapter-lit", "");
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
  const memo = link?.closest("[data-memo]");
  const next = link && memo ? { memo: memo.id, slug: link.dataset.toChapter! } : undefined;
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
