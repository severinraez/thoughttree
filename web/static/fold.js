// Folding: each heading of a memo's text can be collapsed, which hides what
// follows it up to the next heading of the same or a higher level, and
// expanded again. A click on the heading, or on the chevron in the margin left
// of it, does it. Which headings are collapsed is kept in the browser, for
// each memo, by the heading's level and text.
//
// Only the headings at the top level of the text fold, not those in a quote
// or a list, nor the one of the questions above the content (data-asked).
//
// The text is data-live: live.ts replaces it when the page it fetched differs.
// So that it compares equal while nothing but the folds differ, live.ts calls
// prepareFolds on the fetched page too, as it does for diagrams.
import { elementsOf, previousOf } from "./keep.js";
const headingTags = "h1, h2, h3, h4, h5, h6";
const chevron = '<svg viewBox="0 0 16 16" class="fill-none stroke-current stroke-2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 6l4 4 4-4"/></svg>';
// The keys of the collapsed headings of each memo, by its storage key; read
// from storage on first use.
const folded = new Map();
const storageKey = (memoID) => `folds:${location.pathname}:${memoID}`;
function foldsOf(memoID) {
    const k = storageKey(memoID);
    let set = folded.get(k);
    if (!set) {
        set = new Set();
        try {
            const stored = JSON.parse(localStorage.getItem(k) ?? "[]");
            if (Array.isArray(stored))
                for (const s of stored)
                    if (typeof s === "string")
                        set.add(s);
        }
        catch {
            // Storage is off, or holds something else: nothing is collapsed.
        }
        folded.set(k, set);
    }
    return set;
}
function save(memoID, set) {
    try {
        if (set.size)
            localStorage.setItem(storageKey(memoID), JSON.stringify([...set]));
        else
            localStorage.removeItem(storageKey(memoID));
    }
    catch {
        // Storage is off or full: the folds last until the page is left.
    }
}
const level = (h) => Number(h.tagName[1]);
const memoOf = (el) => el.closest("[data-memo]");
// applyAll applies the folds to the memo's text, twice if it is split (split.ts).
function applyAll(memo) {
    for (const content of memo.querySelectorAll("[data-content]"))
        apply(content);
}
// keysOf returns the key of each heading of the text: its level and text, and
// how many headings with both came before it, so that a heading keeps its
// key while the text around it changes.
function keysOf(headings) {
    const seen = new Map();
    return headings.map((h) => {
        const base = `${level(h)} ${h.textContent?.trim() ?? ""}`;
        const n = seen.get(base) ?? 0;
        seen.set(base, n + 1);
        return `${base} ${n}`;
    });
}
// apply gives the text's headings their chevrons, if they have none yet, and
// hides what the collapsed ones cover. The result depends only on the text
// and the folds, so that two copies of the same text come out equal.
function apply(content) {
    const memo = memoOf(content);
    if (!memo)
        return;
    const headings = elementsOf(content).filter((el) => el.matches(headingTags));
    const set = foldsOf(memo.id);
    const keys = keysOf(headings);
    headings.forEach((h, i) => {
        const collapsed = set.has(keys[i]);
        h.dataset.fold = keys[i];
        h.toggleAttribute("data-folded", collapsed);
        let button = h.firstElementChild;
        if (!button?.matches("button[data-fold-toggle]")) {
            button = h.ownerDocument.createElement("button");
            button.setAttribute("type", "button");
            button.setAttribute("data-fold-toggle", "");
            button.innerHTML = chevron;
            h.prepend(button);
        }
        button.setAttribute("title", collapsed ? "Expand" : "Collapse");
        button.setAttribute("aria-label", `${collapsed ? "Expand" : "Collapse"} “${h.textContent?.trim() ?? ""}”`);
        button.setAttribute("aria-expanded", String(!collapsed));
    });
    // Walk the text with the headings it is in: an element is hidden while
    // any of them is collapsed.
    const open = [];
    for (const el of elementsOf(content)) {
        if (el.matches("[data-asked], [data-chapter-boxes]"))
            continue;
        const isHeading = el.hasAttribute("data-fold");
        if (isHeading) {
            while (open.length && open.at(-1).level >= level(el))
                open.pop();
        }
        el.toggleAttribute("hidden", open.some((o) => o.collapsed));
        if (isHeading)
            open.push({ level: level(el), collapsed: el.hasAttribute("data-folded") });
    }
}
// prepareFolds folds the memo texts in root, a document or a memo.
export function prepareFolds(root) {
    for (const content of root.querySelectorAll("[data-memo] [data-content]"))
        apply(content);
}
// toggleFold collapses or expands the heading and reports whether it did:
// heading must be one that folds.
function toggleFold(heading) {
    const memo = memoOf(heading);
    const key = heading.dataset.fold;
    if (!memo || key === undefined || !heading.closest("[data-content]"))
        return false;
    const set = foldsOf(memo.id);
    if (!set.delete(key))
        set.add(key);
    save(memo.id, set);
    applyAll(memo);
    return true;
}
// unfold expands the heading, if it is collapsed, and reports whether it was.
export function unfold(heading) {
    return heading.hasAttribute("data-folded") && toggleFold(heading);
}
// unfoldTo expands the headings that hide el, and reports whether there were
// any.
export function unfoldTo(el) {
    const content = el.closest("[data-content]");
    const memo = content && memoOf(content);
    if (!content || !memo)
        return false;
    const top = elementsOf(content).find((e) => e.contains(el));
    if (!(top instanceof HTMLElement) || !top.hidden)
        return false;
    const set = foldsOf(memo.id);
    // The headings before it that it is in, nearest first.
    let below = top === el && el.dataset.fold !== undefined ? level(el) : 7;
    for (let h = previousOf(top); h && below > 1; h = previousOf(h)) {
        if (!(h instanceof HTMLElement) || h.dataset.fold === undefined || level(h) >= below)
            continue;
        below = level(h);
        set.delete(h.dataset.fold);
    }
    save(memo.id, set);
    applyAll(memo);
    return true;
}
// The folds are toggled with a click on a heading, unless it selects text or
// follows a link in it, or copies the chapter's. The chevron is a button, for the keyboard. A
// "fold:toggled" event on the memo tells live.ts to lay it out again.
function handle(target) {
    if (!(target instanceof Element))
        return false;
    const heading = target.closest("[data-fold]");
    if (!heading || target.closest("a, [data-copy-memo], [data-copy-chapter]") || !toggleFold(heading))
        return false;
    memoOf(heading)?.dispatchEvent(new Event("fold:toggled", { bubbles: true }));
    return true;
}
document.addEventListener("click", (e) => {
    if (e.button !== 0 || e.defaultPrevented)
        return;
    const selection = getSelection();
    if (selection && !selection.isCollapsed && !(e.target instanceof Element && e.target.closest("[data-fold-toggle]"))) {
        return; // the user is selecting the heading's text, to quote it perhaps
    }
    if (handle(e.target))
        e.preventDefault();
});
// stripFolds removes the chevrons and folds from a copy of a memo's text, so
// that it shows the whole text.
export function stripFolds(copy) {
    for (const button of copy.querySelectorAll("[data-fold-toggle]"))
        button.remove();
    for (const el of copy.querySelectorAll("[data-fold]"))
        el.removeAttribute("data-fold");
    for (const el of copy.querySelectorAll("[data-folded]"))
        el.removeAttribute("data-folded");
    for (const el of copy.querySelectorAll("[hidden]"))
        el.removeAttribute("hidden");
}
