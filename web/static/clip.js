// Clips: what an agent's transcript cuts short, with a button that shows all of
// it (sessions.html). A clip is marked data-clip, and is open with data-open.
// If it has a data-clip-text, that is cut to a few lines, and the button only
// shows if it is really cut, which data-long says: that depends on the
// tooltip's width. Clips can be nested, as the result in a tool call.
const ownText = (clip) => [...clip.querySelectorAll("[data-clip-text]")].find((text) => text.closest("[data-clip]") === clip);
function measure(text) {
    const clip = text.closest("[data-clip]");
    // An open one is not cut, and stays as it was found before.
    if (!clip || !text.clientHeight || clip.hasAttribute("data-open"))
        return;
    // Images are small until it is open.
    clip.toggleAttribute("data-long", text.scrollHeight > text.clientHeight + 1 || text.querySelector("img") !== null);
}
const sizes = new ResizeObserver((changed) => {
    for (const { target } of changed) {
        if (!target.isConnected)
            sizes.unobserve(target);
        else if (target instanceof HTMLElement)
            measure(target);
    }
});
// measureClips finds out which clips in root are cut, at once, so that the
// buttons don't move what is scrolled into view afterwards, and again when
// their size changes.
export function measureClips(root) {
    for (const text of root.querySelectorAll("[data-clip-text]:not([data-measured])")) {
        text.dataset.measured = "";
        measure(text);
        sizes.observe(text);
    }
}
document.addEventListener("click", (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-clip-toggle]") : null;
    const clip = button?.closest("[data-clip]");
    if (!button || !clip)
        return;
    const open = clip.toggleAttribute("data-open");
    button.setAttribute("aria-expanded", String(open));
    button.textContent = open ? "Show less" : "Show all";
    for (const text of clip.querySelectorAll("[data-clip-text]"))
        measure(text);
    if (open)
        return;
    const text = ownText(clip);
    if (text)
        text.scrollTop = 0;
    // Closing a long one would leave the user somewhere below it.
    const view = clip.closest("[data-tip-body]");
    const above = view ? clip.getBoundingClientRect().top - view.getBoundingClientRect().top - 10 : 0;
    if (view && above < 0)
        view.scrollTop += above;
});
