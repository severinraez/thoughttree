"use strict";
// The badges at the edge of the session bar, which show what runs while the bar
// is out of view (bar-badges in bar.html). Each is level with the first circle it
// stands for. That depends on the layout of the bar, so it is measured here.
//
// The glass of the bar bulges around the badges. Its shape and that of its rim
// are made here too, as CSS can't join shapes of which there can be any number.
//
// These are set on the bar and not on the badges: these are live, and a
// style of their own would make them differ from the fetched ones.
const bar = document.getElementById("agent-bar");
const margin = 16; // px, from the centre of a badge to the end of the list
const apart = 24; // px, between the centres of two badges
const ring = 3; // px, how far the glass reaches around a badge; as in input.css
function place() {
    const list = document.getElementById("sessions").getBoundingClientRect();
    const top = bar.getBoundingClientRect().top;
    const badges = [...document.querySelectorAll("#bar-badges > *")];
    const runners = badges.filter((badge) => badge.dataset.badgeOf !== undefined);
    const edge = document.getElementById("bar-badges").offsetLeft; // the right edge of the glass
    const far = 99999; // px, below any window
    let glass = `M0 0H${edge}V${far}H0Z`;
    let rim = `M0 0H99V${far}H0Z`; // all of the edge, without the bulges
    for (const [i, badge] of badges.entries()) {
        const runner = badge.dataset.badgeOf;
        const part = runner === undefined ? document.getElementById("control") : document.querySelector(`[data-agents-of="${CSS.escape(runner)}"]`);
        const circle = part?.querySelector("[data-session]")?.getBoundingClientRect();
        if (!circle)
            continue;
        let y = circle.top + circle.height / 2;
        if (runner !== undefined) {
            // The list scrolls. What is out of view keeps its badge, at the end of the
            // list, with room for those before or after it.
            const before = runners.indexOf(badge);
            const after = runners.length - 1 - before;
            y = Math.max(Math.min(y, list.bottom - margin - after * apart), list.top + margin + before * apart);
        }
        y = Math.round(y - top);
        bar.style.setProperty(`--badge-${i}`, `${y}px`);
        const { width, height } = badge.getBoundingClientRect();
        const r = height / 2 + ring;
        const straight = edge + width / 2 + ring - r;
        glass += `M${edge - 1} ${y - r}H${straight}A${r} ${r} 0 0 1 ${straight} ${y + r}H${edge - 1}Z`;
        rim += `M0 ${y - r}H99V${y + r}H0Z`;
    }
    bar.style.setProperty("--glass-shape", `path("${glass}")`);
    bar.style.setProperty("--rim-shape", `path(evenodd, "${rim}")`);
}
if (bar) {
    // What moves a circle changes the size of a group of the bar or of a runner's
    // group in the list, or scrolls the list.
    const sizes = new ResizeObserver(place);
    const watch = () => {
        sizes.disconnect();
        for (const el of bar.querySelectorAll(":scope > *, #sessions, #sessions > *"))
            sizes.observe(el);
    };
    watch();
    bar.addEventListener("scroll", place, { capture: true, passive: true }); // it doesn't bubble
    document.addEventListener("live:refreshed", () => {
        watch();
        place();
    });
}
