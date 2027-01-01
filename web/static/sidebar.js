// The sidebars, updates and archive, beside the session bar, over a part of the
// canvas. At most one is open. They open with their buttons in the bar, and close
// with them, the × or Escape, and when something would be shown below them
// (live.ts). The settings cover them. Which one is open is kept in the browser,
// for each idea.
import { closeSettings, escapeCloses, settingsOpen } from "./settings.js";
const panels = ["updates", "archive"].map((id) => document.getElementById(id)).filter((el) => el !== null);
const key = `sidebar:${location.pathname}`;
let open;
// show brings the page in line with what is open. An update may replace the
// buttons, so it runs again then.
function show() {
    for (const panel of panels) {
        panel.hidden = panel !== open;
        panel.inert = settingsOpen(); // what they cover must not get the focus
    }
    for (const button of document.querySelectorAll("#agent-bar [data-sidebar-toggle]")) {
        button.setAttribute("aria-pressed", String(button.dataset.sidebarToggle === open?.id && !settingsOpen()));
    }
}
function choose(panel) {
    open = panel;
    try {
        if (open)
            localStorage.setItem(key, open.id);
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
    const { id } = open;
    const focused = open.contains(document.activeElement);
    choose(undefined);
    if (focused)
        document.getElementById(`${id}-toggle`)?.focus({ preventScroll: true });
}
// coveredBySidebar returns how wide the part of the view is, from its left edge,
// that the open sidebar lies over.
export function coveredBySidebar(view) {
    return open ? Math.max(0, open.getBoundingClientRect().right - view.getBoundingClientRect().left) : 0;
}
// flash goes to an archived memo in the list and lets its row flash.
let flashing;
function flash(memo) {
    const row = document.querySelector(`#archive-list [data-archived="${CSS.escape(memo)}"]`);
    if (!row)
        return;
    row.scrollIntoView({ block: "nearest", behavior: "smooth" });
    for (const other of document.querySelectorAll("[data-archived][data-flash]"))
        other.removeAttribute("data-flash");
    void row.offsetWidth; // start the animation again if it was running
    row.toggleAttribute("data-flash", true);
    clearTimeout(flashing);
    flashing = window.setTimeout(() => row.removeAttribute("data-flash"), 1600);
}
if (panels.length > 0) {
    const legacy = `updates:${location.pathname}`; // before there was an archive
    try {
        const name = localStorage.getItem(key) ?? (localStorage.getItem(legacy) !== null ? "updates" : "");
        localStorage.removeItem(legacy);
        open = panels.find((panel) => panel.id === name);
    }
    catch {
        // Storage is off.
    }
    show();
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const button = e.target.closest("[data-sidebar-toggle]");
        if (button) {
            const panel = panels.find((panel) => panel.id === button.dataset.sidebarToggle);
            // One that the settings covered comes back into view.
            if (!closeSettings() && open === panel)
                closeSidebar();
            else
                choose(panel);
            return;
        }
        // A reference to an archived memo (memoref.go) shows it in the archive.
        const ref = e.target.closest("[data-archived-ref]");
        const archive = panels.find((panel) => panel.id === "archive");
        if (!ref || !archive || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)
            return;
        e.preventDefault();
        closeSettings();
        choose(archive);
        flash(ref.dataset.archivedRef);
    });
    // After the listener of the settings, which cover the sidebars, and before
    // those of live.ts, which are about what is behind them.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing || !open || !escapeCloses(open, e.target))
            return;
        e.stopImmediatePropagation();
        e.preventDefault();
        closeSidebar();
    }, { capture: true });
    document.addEventListener("live:refreshed", show);
    document.addEventListener("settings:toggled", show);
}
