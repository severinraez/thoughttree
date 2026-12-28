// Links to source code in memos (sourcelink.go): where they open. The server
// lists the places in #file-places, this machine first, if the idea allows a
// runner whose files can be opened. A menu below a hovered or focused link then
// offers them. The choice is for all such links in the memo, and is kept in the
// browser, for each memo; until there is one, they open on this machine, as
// the server has them. Links that open elsewhere show the place's name
// (data-file-on, input.css).
//
// The memo's text is data-live, so live.ts calls prepareFileLinks on the
// fetched page too, as it does for folds.
function placesOf(doc) {
    return [...doc.querySelectorAll("#file-places > [data-place]")].map((el) => ({
        runner: el.dataset.place,
        label: el.textContent,
        transform: el.dataset.transform,
        hue: el.dataset.hue,
        dot: el.dataset.dot,
    }));
}
// The runner chosen for each memo, by its storage key; empty for this machine.
// Read from storage on first use.
const chosen = new Map();
const storageKey = (memo) => `file-place:${location.pathname}:${memo}`;
function choiceOf(memo) {
    const k = storageKey(memo);
    if (!chosen.has(k)) {
        let stored = null;
        try {
            stored = localStorage.getItem(k);
        }
        catch {
            // Storage is off: nothing is chosen.
        }
        chosen.set(k, stored ?? "");
    }
    return chosen.get(k);
}
function choose(memo, runner) {
    const k = storageKey(memo);
    chosen.set(k, runner);
    try {
        if (runner)
            localStorage.setItem(k, runner);
        else
            localStorage.removeItem(k);
    }
    catch {
        // Storage is off or full: the choice lasts until the page is left.
    }
}
// placeFor returns where the memo's links open. A choice that the idea doesn't
// allow now is kept, in case it allows it again; they open here meanwhile.
function placeFor(memo, places) {
    const runner = choiceOf(memo);
    return places.find((p) => p.runner === runner) ?? places[0];
}
const selector = "[data-memo] a[data-file-path]";
// prepareFileLinks makes the links in doc open where the user chose.
export function prepareFileLinks(doc) {
    const places = placesOf(doc);
    if (places.length === 0)
        return;
    for (const link of doc.querySelectorAll(selector)) {
        const place = placeFor(link.closest("[data-memo]").id, places);
        link.setAttribute("href", place.transform.replace("{path}", () => link.dataset.filePath));
        if (place.runner) {
            link.setAttribute("data-file-on", place.label);
            link.setAttribute("style", `--file-on: var(--color-${place.hue}-700)`);
        }
        else {
            link.removeAttribute("data-file-on");
            link.removeAttribute("style");
        }
    }
}
// stripFileLinks leaves plain links in a copy of a memo's text.
export function stripFileLinks(copy) {
    for (const link of copy.querySelectorAll("a[data-file-path]")) {
        for (const name of ["data-file-path", "data-file-on", "style"])
            link.removeAttribute(name);
    }
}
(() => {
    const menu = document.getElementById("file-menu");
    const items = menu?.querySelector("[data-items]");
    const template = document.querySelector("#file-menu-item");
    if (!menu || !items || !template)
        return;
    let link = null; // the one the menu is for, or will be
    let opening;
    let closing;
    let quiet = false; // while the focus goes back to a link, which must not open the menu again
    const isOpen = () => menu.matches(":popover-open");
    const linkAt = (target) => (target instanceof Element ? target.closest(selector) : null);
    function hide() {
        clearTimeout(opening);
        clearTimeout(closing);
        opening = closing = undefined;
        if (isOpen())
            menu.hidePopover();
        link = null;
    }
    // show opens the menu for the link, below its line at the height y, or its
    // last line.
    function show(y) {
        const places = placesOf(document);
        if (!link?.isConnected || places.length === 0)
            return;
        const now = placeFor(link.closest("[data-memo]").id, places);
        items.replaceChildren(...places.map((p) => {
            const item = template.content.cloneNode(true).querySelector("button");
            item.dataset.runner = p.runner;
            item.setAttribute("aria-checked", String(p === now));
            item.querySelector("[data-item-dot]").classList.add(p.dot);
            item.querySelector("[data-item-label]").textContent = p.label;
            return item;
        }));
        const lines = [...link.getClientRects()];
        const line = lines.find((r) => y !== undefined && y >= r.top && y <= r.bottom) ?? lines.at(-1);
        if (!line)
            return; // it is out of sight, in a collapsed section
        menu.showPopover();
        const { width, height } = menu.getBoundingClientRect();
        const gap = 4;
        const below = line.bottom + gap;
        menu.style.left = `${Math.max(gap, Math.min(line.left, innerWidth - width - gap))}px`;
        menu.style.top = `${below + height > innerHeight ? Math.max(gap, line.top - gap - height) : below}px`;
    }
    // point has the menu open for the link after a moment, so that it doesn't
    // flash up when the pointer only passes over.
    function point(next, y) {
        clearTimeout(closing);
        closing = undefined;
        if (next === link)
            return;
        hide();
        link = next;
        opening = window.setTimeout(() => show(y), 350);
    }
    // leave closes the menu, unless the pointer gets to it or back in a moment.
    function leave() {
        if (!isOpen())
            hide();
        else
            closing ??= window.setTimeout(hide, 250);
    }
    document.addEventListener("pointerover", (e) => {
        if (e.pointerType === "touch" || e.buttons !== 0)
            return; // no hover, or selecting text
        const next = linkAt(e.target);
        if (next) {
            point(next, e.clientY);
        }
        else if (e.target instanceof Node && menu.contains(e.target)) {
            clearTimeout(closing);
            closing = undefined;
        }
        else if (link && !menu.contains(document.activeElement) && document.activeElement !== link) {
            leave();
        }
    });
    document.documentElement.addEventListener("pointerleave", () => {
        if (link && !menu.contains(document.activeElement))
            leave();
    });
    document.addEventListener("focusin", (e) => {
        const next = linkAt(e.target);
        if (next && !quiet && next.matches(":focus-visible"))
            point(next);
        else if (link && e.target instanceof Node && e.target !== link && !menu.contains(e.target))
            hide();
    });
    // A press elsewhere, also on the link itself, which then opens.
    window.addEventListener("pointerdown", (e) => {
        if (!(e.target instanceof Node && menu.contains(e.target)))
            hide();
    }, { capture: true });
    // The link moves away from under the menu.
    window.addEventListener("scroll", (e) => {
        if (isOpen() && e.target instanceof Node && e.target.contains(link))
            hide();
    }, { capture: true, passive: true });
    window.addEventListener("wheel", hide, { capture: true, passive: true }); // zooms the canvas, too
    window.addEventListener("resize", hide);
    document.addEventListener("live:refreshed", () => {
        if (link && !link.isConnected)
            hide();
    });
    // back gives the focus back to the link, if the menu had it.
    function back(to) {
        if (!menu.contains(document.activeElement))
            return;
        quiet = true;
        to.focus({ preventScroll: true });
        quiet = false;
    }
    items.addEventListener("click", (e) => {
        const item = e.target instanceof Element ? e.target.closest("[data-runner]") : null;
        const to = link;
        if (!item || !to?.isConnected)
            return;
        choose(to.closest("[data-memo]").id, item.dataset.runner);
        prepareFileLinks(document);
        back(to);
        hide();
        to.click();
    });
    // The arrow keys go from the link into the menu, and through it. Escape closes
    // the menu, before it would shrink a maximised memo.
    window.addEventListener("keydown", (e) => {
        if (!isOpen() || !link || e.isComposing)
            return;
        const inside = menu.contains(document.activeElement);
        if (e.key === "Escape") {
            back(link);
            hide();
        }
        else if ((e.key === "ArrowDown" || e.key === "ArrowUp") && (inside || document.activeElement === link)) {
            const all = [...items.querySelectorAll("[data-runner]")];
            const at = all.indexOf(document.activeElement); // -1 on the link
            const next = e.key === "ArrowDown" ? at + 1 : (at < 0 ? all.length : at) - 1;
            all[(next + all.length) % all.length]?.focus();
        }
        else {
            return;
        }
        e.preventDefault();
        e.stopPropagation();
    }, { capture: true });
})();
