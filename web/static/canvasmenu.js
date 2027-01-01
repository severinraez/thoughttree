// The menu that a click on the canvas's background opens there (#canvas-menu):
// newmemo.ts and usermemo.ts handle its items. It doesn't open while something
// else is open or being written: the click then only closes that, or leaves it.
// Dragging the background pans it (live.ts).
const menu = document.getElementById("canvas-menu");
let at = { x: 0, y: 0 }; // where the menu was opened, in the window
let pressed;
// clickedAt returns where the menu was opened, in pixels on the canvas.
export function clickedAt() {
    const view = document.querySelector("main").getBoundingClientRect();
    const canvas = document.querySelector("#canvas.canvas");
    if (!canvas)
        return { x: Math.round(at.x - view.left), y: Math.round(at.y - view.top) };
    const box = canvas.getBoundingClientRect();
    const zoom = box.width / canvas.offsetWidth || 1;
    const origin = (name) => Number.parseFloat(canvas.style.getPropertyValue(name)) || 0;
    return {
        x: Math.round((at.x - box.left) / zoom - origin("--canvas-left")),
        y: Math.round((at.y - box.top) / zoom - origin("--canvas-top")),
    };
}
if (menu) {
    // Before other listeners close what is open.
    document.addEventListener("pointerdown", (e) => {
        pressed = undefined;
        if (e.button !== 0 || !(e.target instanceof Element) || !e.target.matches("#canvas, #backdrop, #backdrop *"))
            return;
        if (document.querySelector(":popover-open, #session-tip:not([hidden]), #canvas [data-maximised]"))
            return;
        if (document.activeElement?.closest("[data-editor], input, textarea, [contenteditable=true]"))
            return;
        if (getSelection()?.isCollapsed === false)
            return;
        pressed = { x: e.clientX, y: e.clientY };
    }, { capture: true });
    document.addEventListener("click", (e) => {
        const from = pressed;
        pressed = undefined;
        if (!from || Math.hypot(e.clientX - from.x, e.clientY - from.y) > 4)
            return;
        at = from;
        menu.showPopover();
        menu.style.left = `${Math.max(8, Math.min(at.x, window.innerWidth - menu.offsetWidth - 8))}px`;
        menu.style.top = `${Math.max(8, Math.min(at.y, window.innerHeight - menu.offsetHeight - 8))}px`;
    });
    // After the item's own listener, which may ask where it was.
    menu.addEventListener("click", () => menu.hidePopover());
    for (const type of ["wheel", "resize"])
        window.addEventListener(type, () => menu.hidePopover(), { passive: true });
}
