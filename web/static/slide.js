// The session bar slides out of view at the left edge of the window, so that the
// canvas has all of its width. Only the right padding of its groups stays in view
// (--bar-edge in input.css). Pointing at that edge slides the bar in, over the
// memos (data-open), and it slides out once the pointer leaves it.
//
// Holding Ctrl alone slides it in as well, until the key is let go.
//
// Escape closes it too, and then it stays closed until the pointer comes back to
// the edge.
//
// It stays while it is in use without the pointer: see inUse. What opens beside
// the bar and the menus of its buttons are not inside it, so they are watched.
//
// A locked bar (barlock.ts) is always open, and none of this changes that.
import { escapeCloses } from "./settings.js";
const bar = document.getElementById("agent-bar");
const openAfter = 30; // ms, so that it doesn't open if the pointer only passes
const closeAfter = 150; // ms, to come back, or to go on to what is beside it
const heldAfter = 200; // ms, so that Ctrl with another key, a click or the wheel doesn't open it
const slides = 110; // ms, a little more than the transition in input.css takes
if (bar) {
    const beside = ["updates", "archive", "settings", "session-tip"].map((id) => document.getElementById(id)).filter((el) => el !== null);
    let over = false; // the pointer, or a file that is dragged, is over the bar
    let pressed = false; // the pointer went down in it, for example to drag in the minimap
    let tabbed = false; // the focus last moved with the Tab key
    let sent = false; // the message is sent, so its field is no longer in use
    let inPlace = 0; // the time at which the bar has slid in
    let gone = 0; // the time at which it has slid out after Escape
    let held = false; // the bar shows because Ctrl is held
    let holding; // Ctrl is down, but not long enough yet
    let opening;
    let closing;
    const isOpen = () => bar.hasAttribute("data-open");
    const locked = () => document.documentElement.hasAttribute("data-bar-locked");
    function inUse() {
        if (pressed || held || bar.querySelector(":popover-open, [data-file-over]"))
            return true;
        if (document.querySelector("#reset-menu:popover-open"))
            return true;
        // A maximised transcript covers the canvas, and is not beside the bar.
        if (beside.some((el) => !el.hidden && !el.hasAttribute("data-full")))
            return true;
        // A click leaves the focus on a button, which doesn't count.
        return !sent && bar.querySelector(tabbed ? ":focus" : ":is([contenteditable], input, select):focus") !== null;
    }
    function open() {
        stay();
        if (isOpen())
            return;
        inPlace = performance.now() + slides;
        bar.toggleAttribute("data-open", true);
    }
    function close() {
        stay();
        if (over || locked() || inUse())
            return;
        hide();
    }
    function hide() {
        bar.removeAttribute("data-open");
        bar.removeAttribute("data-ready");
    }
    function stay() {
        clearTimeout(closing);
        closing = undefined;
    }
    // update runs when something changed that the bar goes by.
    function update() {
        if (locked()) {
            open();
            bar.toggleAttribute("data-ready", true); // nothing slides in below the pointer
        }
        else if (inUse())
            open();
        else if (over)
            stay();
        else if (isOpen())
            closing ??= window.setTimeout(close, closeAfter);
    }
    function point(at) {
        const before = over;
        over = at instanceof Node && bar.contains(at);
        if (over !== before) {
            clearTimeout(opening);
            // While it slides out after Escape, parts of it may pass below the pointer.
            if (over && performance.now() > gone)
                opening = window.setTimeout(open, openAfter);
        }
        update();
    }
    document.addEventListener("pointerover", (e) => {
        if (e.pointerType !== "touch")
            point(e.target);
    });
    document.documentElement.addEventListener("pointerleave", (e) => {
        if (e.pointerType !== "touch")
            point(null); // else the finger is lifted
    });
    // There are no pointer events while something is dragged.
    document.addEventListener("dragover", (e) => point(e.target));
    // What slides in below a resting pointer must not react to it, or the
    // transcript of an agent would open. So the contents wait for it to move
    // (data-ready).
    bar.addEventListener("pointermove", (e) => {
        if (isOpen() && performance.now() > inPlace && (e.movementX !== 0 || e.movementY !== 0))
            bar.toggleAttribute("data-ready", true);
    });
    document.addEventListener("pointerdown", (e) => {
        tabbed = false;
        pressed = e.target instanceof Node && bar.contains(e.target);
        if (e.pointerType !== "touch")
            return;
        // A tap on the edge opens the bar, and one beside the bar closes it.
        point(e.target);
        if (over)
            window.setTimeout(() => bar.toggleAttribute("data-ready", isOpen()), openAfter + slides);
    }, { capture: true });
    for (const type of ["pointerup", "pointercancel"]) {
        document.addEventListener(type, () => {
            pressed = false;
            update();
        }, { capture: true });
    }
    // release runs when Ctrl is let go, or when that can't be noticed any more.
    function release() {
        clearTimeout(holding);
        if (!held)
            return;
        held = false;
        close();
    }
    window.addEventListener("keydown", (e) => {
        if (e.repeat)
            return;
        clearTimeout(holding);
        if (e.key !== "Control" || e.altKey || e.shiftKey || e.metaKey || locked())
            return;
        holding = window.setTimeout(() => {
            held = true;
            open();
        }, heldAfter);
    }, { capture: true });
    window.addEventListener("keyup", (e) => e.key === "Control" && release(), { capture: true });
    for (const type of ["pointerdown", "wheel"]) {
        window.addEventListener(type, () => clearTimeout(holding), { capture: true, passive: true });
    }
    window.addEventListener("blur", release);
    document.addEventListener("visibilitychange", release);
    // The browser would zoom the whole page, when the user only wants to scroll in
    // the bar that Ctrl shows.
    bar.addEventListener("wheel", (e) => e.ctrlKey && e.preventDefault(), { passive: false });
    document.addEventListener("keydown", (e) => {
        if (e.key === "Tab")
            tabbed = true;
        else if (e.key === "Escape")
            tabbed = false;
    }, { capture: true });
    // After the listeners of the settings and the sidebars, which close before the
    // bar does, and before those of live.ts, which are about what is behind it. Of
    // what Escape closes, it always closes only one thing.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing || !isOpen() || pressed || !escapeCloses(bar, bar))
            return;
        const focused = document.activeElement;
        // With a locked bar, a button that was clicked doesn't count either.
        const inBar = focused && bar.contains(focused) && (!locked() || tabbed || focused.matches("[contenteditable], input, select"));
        if (locked() && !inBar)
            return; // it is for what is beside the bar
        if (focused instanceof HTMLElement && inBar) {
            // In the field for a link's address, it goes back to the text.
            if (focused.closest("[data-editor]") && focused.matches("input"))
                return;
            // A draft stays, but the next keys must not go on into it unseen.
            focused.blur();
        }
        tabbed = false;
        e.stopImmediatePropagation();
        e.preventDefault();
        held = false;
        // While the settings or a sidebar are open, or the bar is locked, it only
        // leaves the field.
        if (locked() || inUse())
            return;
        clearTimeout(opening);
        stay();
        gone = performance.now() + slides;
        hide();
    }, { capture: true });
    for (const type of ["focusin", "input"]) {
        bar.addEventListener(type, () => {
            sent = false;
            update();
            bar.toggleAttribute("data-ready", isOpen());
        });
    }
    bar.addEventListener("focusout", () => queueMicrotask(update)); // once the focus has moved on
    // The field gets the focus back after a message is sent, so this waits until
    // that is done. composer:done doesn't bubble.
    let sending = false;
    bar.addEventListener("composer:sent", () => (sending = true));
    bar.addEventListener("composer:done", () => {
        sent = sending;
        sending = false;
        update();
    }, { capture: true });
    document.addEventListener("toggle", update, { capture: true }); // of menus; it doesn't bubble
    document.addEventListener("barlock", update);
    const watch = new MutationObserver(update);
    for (const el of beside)
        watch.observe(el, { attributeFilter: ["hidden", "data-full"] });
    update();
}
