"use strict";
// The lock of the session bar: a locked bar stays open, and the canvas starts to
// its right. It is set as data-bar-locked on <html>, which input.css and slide.ts
// go by. The choice is kept in the browser, for all ideas.
//
// Like theme.ts, this is a plain script and not a module, so that it runs before
// the page shows and nothing moves then. It tells the others of a change with a
// "barlock" event on the document.
(() => {
    const key = "bar-locked";
    // In a narrower window, hardly one memo would fit beside the bar. The switch is
    // hidden there (max-md in bar.html).
    const wide = matchMedia("(width >= 48rem)");
    const root = document.documentElement;
    let chosen = false;
    try {
        chosen = localStorage.getItem(key) !== null;
    }
    catch {
        // Storage is off.
    }
    function apply() {
        const locked = chosen && wide.matches;
        const button = document.getElementById("bar-lock");
        if (button) {
            button.setAttribute("aria-checked", String(locked));
            button.title = locked ? "Let the bar slide out of view" : "Lock the bar: keep it open, with the memos beside it";
        }
        if (root.hasAttribute("data-bar-locked") === locked)
            return;
        root.toggleAttribute("data-bar-locked", locked);
        document.dispatchEvent(new Event("barlock"));
        // For what is placed by the canvas, such as a maximised transcript.
        window.dispatchEvent(new Event("resize"));
    }
    apply();
    document.addEventListener("DOMContentLoaded", apply); // for the switch
    wide.addEventListener("change", apply);
    // Chosen in another tab.
    window.addEventListener("storage", (e) => {
        if (e.key !== key && e.key !== null)
            return;
        chosen = e.newValue !== null;
        apply();
    });
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element) || !e.target.closest("#bar-lock"))
            return;
        chosen = !chosen;
        try {
            if (chosen)
                localStorage.setItem(key, "");
            else
                localStorage.removeItem(key);
        }
        catch {
            // Storage is off or full: the choice lasts until the page is left.
        }
        apply();
    });
})();
