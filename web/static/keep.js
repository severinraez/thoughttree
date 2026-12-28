// Headings stay with what follows them: each heading at the top level of a
// memo's text is put in a box (data-keep) with the element after it, which a
// break between columns does not split (input.css). A short line that is bold as
// a whole, such as **Before** above a picture, counts as a heading, and headings
// that follow each other share a box. One higher than a column breaks after all.
// CSS alone cannot do it: Firefox ignores break-after: avoid.
//
// The boxes are always there, also in a single column, where they change
// nothing. They depend only on the text. live.ts puts them in a fetched page
// too, so that a text that has not changed compares equal.
//
// What goes through the elements of the text must look into the boxes, for which
// there are the functions here.
const longest = 100; // characters of a bold line that counts as a heading
const isHeading = (el) => /^H[1-6]$/.test(el.tagName) || isLabel(el);
function isLabel(el) {
    const bold = el.firstElementChild;
    const text = el.textContent?.trim() ?? "";
    return el.tagName === "P" && bold?.tagName === "STRONG" && text !== "" && text.length <= longest && text === bold.textContent?.trim();
}
// prepareKeep puts the headings in the memo texts of root in boxes, if they are
// in none yet.
export function prepareKeep(root) {
    for (const content of root.querySelectorAll("[data-memo] [data-content]")) {
        for (const first of [...content.children]) {
            if (first.parentElement !== content || !isHeading(first))
                continue;
            const kept = [first];
            let next = first.nextElementSibling;
            while (next && isHeading(next)) {
                kept.push(next);
                next = next.nextElementSibling;
            }
            if (!next || next.matches("hr, [data-keep], [data-chapter-boxes]"))
                continue;
            const box = content.ownerDocument.createElement("div");
            box.setAttribute("data-keep", "");
            first.before(box);
            box.append(...kept, next);
        }
    }
}
// stripKeep takes the text out of the boxes in a copy of it.
export function stripKeep(copy) {
    for (const box of copy.querySelectorAll("[data-keep]"))
        box.replaceWith(...box.childNodes);
}
// elementsOf returns the elements at the top level of the text.
export function elementsOf(content) {
    return [...content.children].flatMap((el) => (el.matches("[data-keep]") ? [...el.children] : [el]));
}
// nextOf and previousOf return the element after or before one at the top level
// of the text.
export function nextOf(el) {
    const next = el.nextElementSibling ?? el.closest("[data-keep]")?.nextElementSibling ?? null;
    return next?.matches("[data-keep]") ? next.firstElementChild : next;
}
export function previousOf(el) {
    const previous = el.previousElementSibling ?? el.closest("[data-keep]")?.previousElementSibling ?? null;
    return previous?.matches("[data-keep]") ? previous.lastElementChild : previous;
}
