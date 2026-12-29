// The buttons next to what is selected in a memo (#selection-tools in
// idea.html): one quotes it in the memo's composer, one highlights it. Next to a
// highlight that is clicked, or that the selection is in, there is one to remove it.
//
// What can be quoted may be anywhere in the memo's body (data-quotable), what
// can be highlighted only in its text; see marker.ts.
import { quoteRange } from "./composer.js";
import { highlight, highlightsAt, highlightsOver, holds, passageOf, rectsOf, unhighlight } from "./marker.js";
(() => {
    const tools = document.querySelector("#selection-tools");
    const quoteButton = tools?.querySelector("[data-quote-selection]");
    const addButton = tools?.querySelector("[data-highlight]");
    const removeButton = tools?.querySelector("[data-unhighlight]");
    if (!tools || !quoteButton || !addButton || !removeButton)
        return;
    let pressed = false; // while the pointer is down, the selection is still being made
    // The highlights last clicked, and which line of the first.
    let clicked = null;
    // selected returns the range selected in a memo, and the composer that it
    // may be quoted into, which a user memo has none of, or null.
    function selected() {
        const selection = document.getSelection();
        if (!selection || selection.isCollapsed || selection.rangeCount === 0)
            return null;
        const range = selection.getRangeAt(0);
        const at = (node) => (node instanceof Element ? node : node.parentElement)?.closest("[data-quotable]");
        const body = at(range.startContainer);
        if (!body || body !== at(range.endContainer) || selection.toString().trim() === "")
            return null;
        const memo = body.closest("[data-memo]");
        const form = memo?.querySelector("form[data-composer]") ?? null;
        return form || memo?.matches("[data-user-memo]") ? { form, range } : null;
    }
    // place shows the buttons below the last of the rectangles, or above the
    // first if there is no room.
    function place(first, last) {
        tools.hidden = false;
        const { offsetWidth: w, offsetHeight: h } = tools;
        let top = last.bottom + 6;
        if (top + h > innerHeight - 4)
            top = first.top - h - 6;
        const left = Math.min(Math.max(4, last.right - w / 2), innerWidth - w - 4);
        tools.style.left = `${left}px`;
        tools.style.top = `${Math.min(Math.max(4, top), innerHeight - h - 4)}px`;
    }
    function update() {
        tools.hidden = true;
        if (pressed)
            return;
        const found = selected();
        if (found) {
            clicked = null;
            const rects = [...found.range.getClientRects()].filter((r) => r.width > 0 || r.height > 0);
            if (rects.length === 0)
                return;
            const passage = passageOf(found.range);
            const over = passage !== undefined && highlightsOver(passage).length > 0;
            quoteButton.hidden = !found.form;
            addButton.hidden = !passage || over;
            removeButton.hidden = !over;
            if (quoteButton.hidden && addButton.hidden && removeButton.hidden) {
                tools.hidden = true;
                return;
            }
            place(rects[0], rects.at(-1));
        }
        else if (clicked) {
            const line = rectsOf(clicked.memoID, clicked.ids[0])[clicked.line];
            if (!line) {
                clicked = null;
                return;
            }
            quoteButton.hidden = addButton.hidden = true;
            removeButton.hidden = false;
            place(line, line);
        }
    }
    document.addEventListener("selectionchange", update);
    document.addEventListener("pointerdown", (e) => {
        // The target may be the icon in a button.
        if ((e.target instanceof Node && tools.contains(e.target)) || !e.isPrimary)
            return;
        pressed = true;
        clicked = null;
        update();
    });
    document.addEventListener("pointerup", () => {
        if (!pressed)
            return;
        pressed = false;
        setTimeout(update); // after the browser has settled the selection
    });
    document.addEventListener("pointercancel", () => (pressed = false));
    document.addEventListener("scroll", update, { capture: true, passive: true });
    window.addEventListener("resize", update);
    document.addEventListener("live:refreshed", update);
    // Before a click on a heading folds what is below it (fold.ts), which may move it.
    document.addEventListener("click", (e) => {
        if (e.button !== 0 || !(e.target instanceof Element) || e.target.closest("a, button") || selected())
            return;
        const memoID = e.target.closest("[data-content]")?.closest("[data-memo]")?.id;
        const [x, y] = [e.clientX, e.clientY];
        const ids = memoID ? highlightsAt(memoID, x, y) : [];
        if (!memoID || ids.length === 0)
            return;
        const line = rectsOf(memoID, ids[0]).findIndex((r) => holds(r, x, y));
        clicked = { memoID, ids, line };
        setTimeout(update);
    }, { capture: true });
    // Escape only takes the button away, before it would shrink a maximised memo.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing || !clicked || tools.hidden)
            return;
        clicked = null;
        update();
        e.preventDefault();
        e.stopPropagation();
    }, { capture: true });
    // Pressing a button must not lose the selection.
    tools.addEventListener("pointerdown", (e) => e.preventDefault());
    tools.addEventListener("mousedown", (e) => e.preventDefault());
    quoteButton.addEventListener("click", () => {
        const found = selected();
        tools.hidden = true;
        if (found?.form)
            quoteRange(found.form, found.range);
    });
    addButton.addEventListener("click", () => {
        const found = selected();
        const passage = found && passageOf(found.range);
        tools.hidden = true;
        if (!passage)
            return;
        document.getSelection()?.removeAllRanges(); // it would cover the highlight
        highlight(passage);
    });
    removeButton.addEventListener("click", () => {
        const found = selected();
        const passage = found && passageOf(found.range);
        tools.hidden = true;
        if (passage)
            unhighlight(passage.memoID, highlightsOver(passage));
        else if (clicked)
            unhighlight(clicked.memoID, clicked.ids);
        clicked = null;
        document.getSelection()?.removeAllRanges();
    });
})();
