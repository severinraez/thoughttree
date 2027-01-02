// The menu that a click on the canvas's background opens there (#canvas-menu), and
// so does dropping a link there that the user draws from a memo (live.ts):
// newmemo.ts and usermemo.ts handle its items. It doesn't open while something
// else is open or being written: the click then only closes that, or leaves it.
// Dragging the background pans it (live.ts).

const menu = document.getElementById("canvas-menu");
let at = { x: 0, y: 0 }; // where the menu was opened, in the window
let source: HTMLElement | undefined; // the memo that the link comes from
let closed: (() => void) | undefined; // once the menu closes
let pressed: { x: number; y: number } | undefined;

// linkFrom returns the ID of the memo to link the new one to, or "".
export const linkFrom = (): string => source?.id ?? "";

// onBackground reports whether target is the canvas's background.
export const onBackground = (target: Element | null): boolean => target?.matches("#canvas, #backdrop, #backdrop *") ?? false;

// offerLinked opens the menu at a point of the window, for a memo that is linked
// to the memo from, and calls done once the menu is closed.
export function offerLinked(from: HTMLElement, title: string, point: { x: number; y: number }, done: () => void): void {
  if (!menu) return done();
  open(menu, point, from, title);
  closed = done;
}

function open(menu: HTMLElement, point: { x: number; y: number }, from?: HTMLElement, title = ""): void {
  at = point;
  source = from;
  const linked = menu.querySelector<HTMLElement>("[data-linked]")!;
  linked.hidden = !from;
  linked.textContent = from ? `Linked to “${title}”` : "";
  menu.showPopover();
  menu.style.left = `${Math.max(8, Math.min(at.x, window.innerWidth - menu.offsetWidth - 8))}px`;
  menu.style.top = `${Math.max(8, Math.min(at.y, window.innerHeight - menu.offsetHeight - 8))}px`;
}

// clickedAt returns where the menu was opened, in pixels on the canvas.
export function clickedAt(): { x: number; y: number } {
  const view = document.querySelector("main")!.getBoundingClientRect();
  const canvas = document.querySelector<HTMLElement>("#canvas.canvas");
  if (!canvas) return { x: Math.round(at.x - view.left), y: Math.round(at.y - view.top) };
  const box = canvas.getBoundingClientRect();
  const zoom = box.width / canvas.offsetWidth || 1;
  const origin = (name: string) => Number.parseFloat(canvas.style.getPropertyValue(name)) || 0;
  return {
    x: Math.round((at.x - box.left) / zoom - origin("--canvas-left")),
    y: Math.round((at.y - box.top) / zoom - origin("--canvas-top")),
  };
}

if (menu) {
  // Before other listeners close what is open.
  document.addEventListener(
    "pointerdown",
    (e) => {
      pressed = undefined;
      if (e.button !== 0 || !(e.target instanceof Element) || !onBackground(e.target)) return;
      if (document.querySelector(":popover-open, #session-tip:not([hidden]), #canvas [data-maximised]")) return;
      if (document.activeElement?.closest("[data-editor], input, textarea, [contenteditable=true]")) return;
      if (getSelection()?.isCollapsed === false) return;
      pressed = { x: e.clientX, y: e.clientY };
    },
    { capture: true },
  );
  document.addEventListener("click", (e) => {
    const from = pressed;
    pressed = undefined;
    if (!from || Math.hypot(e.clientX - from.x, e.clientY - from.y) > 4) return;
    open(menu, from);
  });
  menu.addEventListener("beforetoggle", (e) => {
    if (e.newState !== "closed") return;
    closed?.();
    closed = undefined;
  });
  // After the item's own listener, which may ask where it was.
  menu.addEventListener("click", () => menu.hidePopover());
  for (const type of ["wheel", "resize"]) window.addEventListener(type, () => menu.hidePopover(), { passive: true });
}
