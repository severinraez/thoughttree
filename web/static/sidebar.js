// The sidebars, updates and archive, beside the session bar, over a part of the
// canvas, as the settings are (settings.ts). They open with their buttons in the
// bar, and close with them, the × or Escape, and when something would be shown
// below them (live.ts). At most one is open: opening one hides the other. The
// settings cover them. The choice is kept in the browser, for each idea. The
// buttons may be replaced when the page updates, so they are marked again then.
import { closeSettings, settingsOpen } from "./settings.js";
const names = ["updates", "archive"].filter((name) => document.getElementById(name));
const key = `sidebar:${location.pathname}`;
let open = "";
function show() {
    for (const name of names)
        document.getElementById(name).hidden = name !== open;
    for (const button of document.querySelectorAll("#agent-bar [data-sidebar-toggle]")) {
        button.setAttribute("aria-pressed", String(button.getAttribute("data-sidebar-toggle") === open && !settingsOpen()));
    }
}
function choose(name) {
    open = name;
    try {
        if (open)
            localStorage.setItem(key, open);
        else
            localStorage.removeItem(key);
    }
    catch {
        // Storage is off or full: the choice lasts until the page is left.
    }
    show();
}
export function closeSidebar() {
    if (!open)
        return;
    const focused = document.getElementById(open)?.contains(document.activeElement);
    const toggle = document.getElementById(`${open}-toggle`);
    choose("");
    if (focused)
        toggle?.focus({ preventScroll: true });
}
// coveredBySidebar returns how wide the part of the view is, from its left edge,
// that the open sidebar lies over.
export function coveredBySidebar(view) {
    const panel = open ? document.getElementById(open) : null;
    return panel ? Math.max(0, panel.getBoundingClientRect().right - view.getBoundingClientRect().left) : 0;
}
if (names.length > 0) {
    const legacy = `updates:${location.pathname}`; // before there was an archive
    try {
        open = localStorage.getItem(key) ?? (localStorage.getItem(legacy) !== null ? "updates" : "");
        localStorage.removeItem(legacy);
    }
    catch {
        // Storage is off.
    }
    if (!names.includes(open))
        open = ""; // the settings were a sidebar once
    let flashing;
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const button = e.target.closest("[data-sidebar-toggle]");
        if (button) {
            const name = button.getAttribute("data-sidebar-toggle") ?? "";
            // A sidebar that the settings covered comes back into view.
            if (!closeSettings() && open === name)
                closeSidebar();
            else
                choose(name);
            return;
        }
        // A memo reference to an archived memo (memoref.go) opens the archive
        // and lets the memo's row flash there.
        const ref = e.target.closest("[data-archived-ref]");
        if (!ref || !names.includes("archive") || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)
            return;
        e.preventDefault();
        closeSettings();
        choose("archive");
        const row = document.querySelector(`#archive-list [data-archived="${ref.dataset.archivedRef ?? ""}"]`);
        if (!row)
            return;
        row.scrollIntoView({ block: "nearest", behavior: "smooth" });
        for (const other of document.querySelectorAll("[data-archived][data-flash]"))
            other.removeAttribute("data-flash");
        void row.offsetWidth; // start the animation again if it was running
        row.toggleAttribute("data-flash", true);
        clearTimeout(flashing);
        flashing = window.setTimeout(() => row.removeAttribute("data-flash"), 1600);
    });
    // After the listener of the settings, which cover the sidebars, and before
    // those of live.ts, which are about what is behind them.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing || !open)
            return;
        // What is open over the page, or written or dragged beside them, comes first.
        const tip = document.getElementById("session-tip");
        if (tip?.hidden === false && !tip.hasAttribute("data-full"))
            return;
        const target = e.target instanceof Element ? e.target : null;
        const inside = document.getElementById(open)?.contains(target);
        const first = ":popover-open, [data-zoom]:not([hidden]), #selection-tools:not([hidden]), [data-dragging], [data-resizing], [data-linking]";
        if (document.querySelector(first))
            return;
        if (!inside && target?.closest("[data-editor], input, textarea, select"))
            return;
        e.stopImmediatePropagation();
        e.preventDefault();
        closeSidebar();
    }, { capture: true });
    document.addEventListener("live:refreshed", show);
    document.addEventListener("settings:toggled", show);
    show();
}
