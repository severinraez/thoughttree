// The settings (settings.html), beside the session bar, over a part of the
// canvas, which can still be used. They open with their button in the bar, and
// close with it, the × or Escape, and when something shows a memo. What is
// written in them and not saved stays, as they are only hidden.
//
// The list of chapters goes to a chapter and marks the one the user is at. The
// settings open where they were left, in this tab, or else at the chapter where
// they were left last in this browser.
const root = document.getElementById("settings");
const scroller = root?.querySelector("[data-settings-scroll]");
const chapters = [...(root?.querySelectorAll("[data-settings-chapter]") ?? [])];
const jumps = [...(root?.querySelectorAll("[data-settings-jump]") ?? [])];
const openKey = `settings:${location.pathname}`; // in the tab: how far they are scrolled while they are open, for a reload
const chapterKey = "settings-chapter";
let left; // how far they were scrolled when they were closed
let current = "";
// The chapter chosen in the list. It stays marked until the user scrolls, also
// if it is too close to the end to get to the top.
let chosen = "";
let byUser = false; // the user did something in the page since that may scroll it
export function settingsOpen() {
    return root?.hidden === false;
}
// closeSettings reports whether they were open.
export function closeSettings() {
    if (!root || !scroller || !settingsOpen())
        return false;
    left = scroller.scrollTop;
    const focused = root.contains(document.activeElement);
    root.hidden = true;
    update();
    if (focused)
        document.getElementById("settings-toggle")?.focus({ preventScroll: true });
    return true;
}
// escapeCloses reports whether Escape, pressed at the target, is for a panel
// beside the session bar: the settings or a sidebar. What is open or dragged in
// front of it comes first, and so does what is being written beside it.
export function escapeCloses(panel, target) {
    const front = "#session-tip:not([hidden], [data-full]), :popover-open, [data-zoom]:not([hidden]), " +
        "#selection-tools:not([hidden]), [data-dragging], [data-resizing], [data-linking]";
    if (document.querySelector(front))
        return false;
    if (!(target instanceof Element) || panel.contains(target))
        return true;
    return !target.closest("[data-editor], input, textarea, select");
}
function openSettings() {
    if (!root || !scroller)
        return;
    root.hidden = false;
    update();
    if (!current) {
        // The first time since the page was loaded.
        try {
            go(localStorage.getItem(chapterKey) ?? "", "instant");
        }
        catch {
            // Storage is off.
        }
    }
    if (left !== undefined)
        scroller.scrollTop = left;
    byUser = false;
    mark();
    scroller.focus({ preventScroll: true });
}
// update makes the rest of the page fit whether the settings are open. The button
// may be replaced when the page updates, so it runs again then.
function update() {
    const open = settingsOpen();
    document.getElementById("settings-toggle")?.setAttribute("aria-pressed", String(open));
    try {
        if (open)
            sessionStorage.setItem(openKey, String(scroller?.scrollTop ?? 0));
        else
            sessionStorage.removeItem(openKey);
    }
    catch {
        // Storage is off or full: a reload closes them.
    }
    document.dispatchEvent(new Event("settings:toggled"));
}
function go(name, behavior) {
    const chapter = chapters.find((c) => c.dataset.settingsChapter === name);
    if (!chapter || !scroller)
        return;
    chosen = name;
    byUser = false;
    mark();
    // The first one has the page's margin above it.
    scroller.scrollTo({ top: chapter === chapters[0] ? 0 : chapter.offsetTop, behavior });
}
// mark marks the chapter the user is at in the list: the one at a line that
// moves from the top of the window to its bottom while the user scrolls from
// the start to the end, so that each chapter has its turn.
function mark() {
    if (!scroller)
        return;
    const room = scroller.scrollHeight - scroller.clientHeight;
    const line = scroller.scrollTop + (room > 0 ? scroller.scrollTop / room : 0) * scroller.clientHeight;
    const at = chapters.findLast((c) => c.offsetTop <= line + 1) ?? chapters[0];
    const name = chosen || (at?.dataset.settingsChapter ?? "");
    if (name === current)
        return;
    current = name;
    for (const jump of jumps) {
        if (jump.dataset.settingsJump === name) {
            jump.setAttribute("aria-current", "true");
            // In a narrow window the list scrolls sideways.
            const list = jump.parentElement;
            list.scrollLeft = jump.offsetLeft - (list.clientWidth - jump.offsetWidth) / 2;
        }
        else {
            jump.removeAttribute("aria-current");
        }
    }
    try {
        localStorage.setItem(chapterKey, name);
    }
    catch {
        // Storage is off or full: they open at the start.
    }
}
if (root && scroller) {
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const jump = e.target.closest("[data-settings-jump]");
        if (jump)
            go(jump.dataset.settingsJump ?? "", "smooth");
        else if (e.target.closest("[data-settings-close]"))
            closeSettings();
        else if (e.target.closest("[data-settings-toggle]") && !closeSettings())
            openSettings();
    });
    scroller.addEventListener("scroll", () => {
        if (byUser)
            chosen = "";
        mark();
    });
    for (const type of ["wheel", "touchmove", "pointerdown", "keydown"]) {
        scroller.addEventListener(type, () => (byUser = true), { passive: true });
    }
    // Before the other listeners for Escape, which are about what is behind them.
    // live.ts, which has most of them, runs after this module.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing || !settingsOpen() || !escapeCloses(root, e.target))
            return;
        const target = e.target instanceof HTMLElement ? e.target : null;
        const editor = target?.closest("[data-editor]");
        // In the field for a link's address, it goes back to the text.
        if (editor && !target.closest(".ql-editor"))
            return;
        e.stopImmediatePropagation();
        e.preventDefault();
        // In a field it only leaves that, so that nobody closes the settings
        // with a text that is not saved.
        if (root.contains(target) && (editor || target.matches("input[type=text], textarea"))) {
            target.blur();
            scroller.focus({ preventScroll: true });
        }
        else {
            closeSettings();
        }
    }, { capture: true });
    // Other keys are not for what is behind them either, such as the arrow keys for
    // the columns of a maximised memo.
    root.addEventListener("keydown", (e) => e.stopPropagation());
    // Back and Forward go to memos, which should then be seen.
    window.addEventListener("popstate", () => closeSettings());
    document.addEventListener("live:refreshed", update);
    window.addEventListener("pagehide", update);
    let at = null;
    try {
        at = sessionStorage.getItem(openKey);
    }
    catch {
        // Storage is off.
    }
    if (at !== null) {
        left = Number(at);
        openSettings();
    }
}
