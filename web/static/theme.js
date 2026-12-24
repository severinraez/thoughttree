"use strict";
// Light or dark mode: what the user chose in the settings sidebar, or else
// what the operating system uses. It is set as data-theme on <html>, which
// input.css goes by. The choice is kept in the browser, for all ideas.
//
// This is a plain script in the head (layout.html), not a module, so that it
// runs before the page shows and a dark page doesn't flash up white. It tells
// the others of a change with a "themechange" event on the document.
//
// For the same reason it hides the line of the trail if the user turned it off
// (data-trail-off on <html>); trail.ts does the rest.
(() => {
    const key = "theme"; // "light" or "dark", none for the system's
    const system = matchMedia("(prefers-color-scheme: dark)");
    let chosen = "";
    try {
        chosen = localStorage.getItem(key) ?? "";
    }
    catch {
        // Storage is off.
    }
    function apply() {
        const root = document.documentElement;
        const theme = chosen === "light" || chosen === "dark" ? chosen : system.matches ? "dark" : "light";
        if (root.dataset.theme !== theme) {
            root.dataset.theme = theme;
            document.dispatchEvent(new Event("themechange"));
        }
        for (const option of document.querySelectorAll("[data-theme-option]")) {
            option.checked = option.value.toLowerCase() === (chosen || "system");
        }
    }
    apply();
    try {
        document.documentElement.toggleAttribute("data-trail-off", localStorage.getItem("trail") === "off");
    }
    catch {
        // Storage is off.
    }
    document.addEventListener("DOMContentLoaded", apply); // for the switch
    system.addEventListener("change", apply);
    // Chosen in another tab.
    window.addEventListener("storage", (e) => {
        if (e.key !== key && e.key !== null)
            return;
        chosen = e.newValue ?? "";
        apply();
    });
    document.addEventListener("change", (e) => {
        if (!(e.target instanceof HTMLInputElement) || !e.target.matches("[data-theme-option]"))
            return;
        const value = e.target.value.toLowerCase();
        chosen = value === "system" ? "" : value;
        try {
            if (chosen)
                localStorage.setItem(key, chosen);
            else
                localStorage.removeItem(key);
        }
        catch {
            // Storage is off or full: the choice lasts until the page is left.
        }
        apply();
    });
})();
