// Wide parts of a memo's text: code blocks, images, diagrams and tables may be
// wider than the text. Each starts at the left of the text and grows to the
// right edge of the memo, and once it is there, to the left, up to the whole
// width of the memo; input.css does that. It must know how far a part is
// indented, in a list or a quote, which is measured here (--indent). Tables at
// the top level of the text have boxes for this (table.ts).
const parts = "pre, img, [data-diagram-box], table";
const nested = `:is(li, blockquote) :is(${parts})`;
// All that may be wider than the text.
export const wideParts = "pre, img, [data-table], :is(li, blockquote) table";
// How wide a scrollbar is, 0 if it lies over the content (--scrollbar).
const probe = document.createElement("div");
probe.style.cssText = "position: absolute; visibility: hidden; width: 100px; height: 100px; overflow: scroll";
document.body.append(probe);
document.documentElement.style.setProperty("--scrollbar", `${probe.offsetWidth - probe.clientWidth}px`);
probe.remove();
const nestedIn = (root) => [...root.querySelectorAll(nested)];
// placeWide tells the parts in lists and quotes how far they are indented. That
// does not depend on the size of the memo, and can be read while they are hidden
// in a collapsed chapter.
export function placeWide(content) {
    for (const el of nestedIn(content)) {
        let indent = 0;
        for (let up = el.parentElement; up && up !== content; up = up.parentElement) {
            const style = getComputedStyle(up);
            for (const side of [style.marginLeft, style.borderLeftWidth, style.paddingLeft])
                indent += Number.parseFloat(side) || 0;
        }
        const value = `${Math.round(indent * 100) / 100}px`;
        if (el.style.getPropertyValue("--indent") !== value)
            el.style.setProperty("--indent", value);
    }
}
// prepareWide gives the parts in a fetched page the same indents as in this
// one, so that a text that has not changed compares equal.
export function prepareWide(doc) {
    for (const content of document.querySelectorAll("[data-memo] [data-content]")) {
        const next = doc.getElementById(content.id);
        if (!next)
            continue;
        const others = nestedIn(next);
        nestedIn(content).forEach((el, i) => {
            const style = el.getAttribute("style");
            if (style !== null)
                others[i]?.setAttribute("style", style);
        });
    }
}
// stripWide removes the indents from a copy of a memo's text.
export function stripWide(copy) {
    for (const el of copy.querySelectorAll(parts)) {
        el.style.removeProperty("--indent");
        if (el.getAttribute("style") === "")
            el.removeAttribute("style");
    }
}
// wideReach returns how far left of the text its widest part goes.
export function wideReach(content) {
    const box = content.getBoundingClientRect();
    const scale = box.width / content.offsetWidth || 1; // the canvas may be zoomed
    const text = box.left / scale + Number.parseFloat(getComputedStyle(content).paddingLeft);
    const lefts = [...content.querySelectorAll(wideParts)].filter((el) => el.getClientRects().length > 0);
    return Math.max(0, ...lefts.map((el) => text - el.getBoundingClientRect().left / scale));
}
