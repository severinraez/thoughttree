"use strict";
// The inactive agents in the session bar: pointing at a section of the running
// agents shows the section's other agents, in a panel below the group of the
// agents. Until then, a circle in the section only counts them.
//
// An update replaces the sections and the lists, so what shows goes by a style
// sheet instead of by attributes, which would be lost for a moment each time.
const agents = document.getElementById("agents");
const panel = document.getElementById("inactive-agents");
if (agents && panel) {
    const sheet = new CSSStyleSheet();
    document.adoptedStyleSheets.push(sheet);
    // Sections are known by their runner, which is "" if there is only host.
    let pointed; // the section pointed at, or opened with a click
    let held; // the section of the agent whose transcript is open
    let keyboard = false; // it was opened with the keyboard
    let closing;
    let switching;
    let next; // the section to switch to
    const listOf = (runner) => panel.querySelector(`[data-inactive-of="${CSS.escape(runner)}"]`);
    const sectionAt = (target) => target instanceof Element ? target.closest("[data-agents-of]")?.dataset.agentsOf : undefined;
    const inTip = (target) => target instanceof Element && target.closest("#session-tip") !== null;
    function render() {
        const runner = pointed ?? held;
        if (runner === undefined || !listOf(runner)) {
            sheet.replaceSync("");
            return;
        }
        const name = `"${CSS.escape(runner)}"`;
        sheet.replaceSync(`
      #agents { z-index: 20; }
      #inactive-agents { display: flex; }
      #inactive-agents [data-inactive-of=${name}] { display: block; }
      [data-agents-of=${name}] [data-inactive-preview] { opacity: 0; }`);
        // It scrolls if the window ends before it does.
        panel.style.maxHeight = `${Math.max(96, window.innerHeight - panel.getBoundingClientRect().top - 8)}px`;
    }
    function stay() {
        clearTimeout(closing);
        clearTimeout(switching);
        closing = switching = next = undefined;
    }
    function open(runner) {
        stay();
        keyboard = false;
        if (runner === pointed)
            return;
        pointed = runner;
        render();
    }
    // On the way down to the panel, the pointer passes the sections in between. So
    // another section shows its agents only once the pointer no longer moves down.
    function switchTo(runner) {
        clearTimeout(switching);
        next = runner;
        switching = window.setTimeout(() => open(runner), 200);
    }
    document.addEventListener("pointerover", (e) => {
        if (e.pointerType === "touch")
            return; // a tap is a click
        const runner = sectionAt(e.target);
        if (runner !== undefined && runner !== pointed) {
            clearTimeout(closing);
            closing = undefined;
            if (pointed === undefined)
                open(runner);
            else if (next !== runner)
                switchTo(runner);
        }
        else if (e.target instanceof Node && agents.contains(e.target)) {
            stay();
        }
        else if (pointed !== undefined && !keyboard) {
            clearTimeout(switching);
            next = undefined;
            // Leave time to cross the gap.
            closing ??= window.setTimeout(() => open(undefined), 300);
        }
    });
    agents.addEventListener("pointermove", (e) => {
        if (next !== undefined && e.movementY > 0)
            switchTo(next);
    });
    document.documentElement.addEventListener("pointerleave", (e) => {
        if (e.pointerType === "touch")
            return; // the finger is lifted
        if (pointed !== undefined && !keyboard)
            closing ??= window.setTimeout(() => open(undefined), 300);
    });
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const preview = e.target.closest("[data-inactive-preview]");
        if (preview) {
            const runner = sectionAt(preview);
            open(runner);
            if (e.detail === 0) {
                keyboard = true;
                listOf(runner)?.querySelector("button")?.focus();
            }
        }
        else if (!agents.contains(e.target) && !inTip(e.target)) {
            open(undefined);
        }
    });
    document.addEventListener("focusin", (e) => {
        if (keyboard && e.target instanceof Node && !panel.contains(e.target) && !inTip(e.target))
            open(undefined);
    });
    // Escape closes an open transcript first (live.ts).
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || !keyboard || held !== undefined || !panel.contains(document.activeElement))
            return;
        document.querySelector(`[data-agents-of="${CSS.escape(pointed)}"] [data-inactive-preview]`)?.focus();
    }, { capture: true });
    // While an inactive agent's transcript is open, its circle stays in view.
    document.addEventListener("session:shown", (e) => {
        const circle = document.getElementById(e.detail);
        const runner = circle?.closest("[data-inactive-of]")?.dataset.inactiveOf;
        if (runner === held)
            return;
        held = runner;
        render();
        if (held !== undefined && pointed === undefined)
            circle.scrollIntoView({ block: "nearest" });
    });
    document.addEventListener("live:refreshed", render);
    window.addEventListener("resize", render);
}
