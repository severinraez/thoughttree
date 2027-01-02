// Starters: the inputs that a memo was created for, at the bottom of the memo.
// A long one is cut to a few lines (memo.html), and "Show all" shows the rest.
// Only the browser knows whether one is cut, as that depends on the memo's
// width. Which are open is kept until the page is left.
//
// They are in the part of a memo that live.ts replaces when the page it
// fetched differs. So that it compares equal, live.ts calls prepareStarters
// on the fetched page too, as it does for the folds.
// By keyOf: those that are cut, or were before they were opened, and those
// that are open.
const long = new Set();
const open = new Set();
// An input can have started several memos.
const keyOf = (starter) => `${starter.closest("[data-memo]")?.id} ${starter.dataset.starter}`;
function apply(starter) {
    const key = keyOf(starter);
    const isOpen = open.has(key);
    starter.toggleAttribute("data-long", long.has(key));
    starter.toggleAttribute("data-open", isOpen);
    const button = starter.querySelector("[data-starter-toggle]");
    if (!button)
        return;
    button.setAttribute("aria-expanded", String(isOpen));
    button.textContent = isOpen ? "Show less" : "Show all";
}
// prepareStarters marks the starters in root, a document or a memo, that are
// long or open.
export function prepareStarters(root) {
    for (const starter of root.querySelectorAll("[data-starter]"))
        apply(starter);
}
// measure finds out whether the starter that text belongs to is cut. An open
// one is not, and stays as it was found before.
function measure(text) {
    const starter = text.closest("[data-starter]");
    if (!starter?.isConnected || !text.clientHeight || starter.hasAttribute("data-open"))
        return;
    const key = keyOf(starter);
    if (text.scrollHeight > text.clientHeight + 1)
        long.add(key);
    else
        long.delete(key);
    if (starter.hasAttribute("data-long") !== long.has(key))
        apply(starter);
}
// The size changes with the memo's width, and is reported at first too.
const sizes = new ResizeObserver((entries) => {
    for (const { target } of entries)
        if (target instanceof HTMLElement)
            measure(target);
});
function observe() {
    sizes.disconnect(); // forget those that were replaced
    for (const text of document.querySelectorAll("[data-starter-text]"))
        sizes.observe(text);
}
observe();
document.addEventListener("live:refreshed", observe);
document.addEventListener("split:changed", observe);
document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element) || !e.target.closest("[data-starter-toggle]"))
        return;
    const starter = e.target.closest("[data-starter]");
    if (!starter)
        return;
    const key = keyOf(starter);
    if (!open.delete(key))
        open.add(key);
    // A memo that is split has it twice.
    for (const s of document.querySelectorAll("[data-starter]"))
        if (keyOf(s) === key)
            apply(s);
    // Closing a long one above the view would leave the user somewhere else.
    if (!open.has(key)) {
        const box = starter.closest("[data-scroll]");
        if (!box)
            return;
        const view = box.getBoundingClientRect();
        const scale = view.height / box.offsetHeight || 1; // the canvas may be zoomed
        const above = (starter.getBoundingClientRect().top - view.top) / scale - 10;
        if (above < 0)
            box.scrollTop += above;
    }
});
