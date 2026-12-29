// Columns that scroll sideways: text too long for the columns that fit side by
// side goes on in columns to the right, and scrolls there by itself. Memos have
// them (data-cols-flow in input.css), and a maximised transcript of an agent. The
// functions take the element that has the columns and scrolls.

// While columns are turned, where they will come to rest.
let turning: { content: HTMLElement; to: number } | undefined;

// step returns how far apart the columns are.
export function step(content: HTMLElement): number {
  const style = getComputedStyle(content);
  const cols = Number.parseInt(style.columnCount) || 1;
  const gap = Number.parseFloat(style.columnGap) || 0;
  const width = content.clientWidth - Number.parseFloat(style.paddingLeft) - Number.parseFloat(style.paddingRight);
  return (width + gap) / cols;
}

const endOf = (content: HTMLElement) => content.scrollWidth - content.clientWidth;

// edge returns the scroll position nearest to x that starts with a whole column
// (or ends with one, at the end).
export function edge(content: HTMLElement, x: number): number {
  const by = step(content);
  return Math.max(0, Math.min(endOf(content), by > 0 ? Math.round(x / by) * by : x));
}

// restsAt returns the scroll position, or while the columns are turned, the one
// where they will come to rest.
export const restsAt = (content: HTMLElement) => (turning?.content === content ? turning.to : content.scrollLeft);

// turn scrolls by a number of columns, to the left if it is negative. While they
// are still moving it counts from where they will come to rest, so that none is
// lost when a key is pressed quickly.
export function turn(content: HTMLElement, cols: number): void {
  turnTo(content, restsAt(content) + cols * step(content));
}

// turnTo scrolls to the edge of a column nearest to x. A new layout on the way
// does not undo it (see endTurn).
export function turnTo(content: HTMLElement, x: number): void {
  const to = edge(content, x);
  // Without a way to go there is no scrollend.
  turning = Math.abs(to - content.scrollLeft) > 1 ? { content, to } : undefined;
  content.scrollTo({ left: to, behavior: "smooth" });
}

// endTurn returns the same as restsAt, and stops counting from there. It is for a
// new layout, which ends the scrolling: the turn is then to be completed. An update
// of the page may have replaced the element, but not its ID.
export function endTurn(content: HTMLElement): number {
  if (!turning || (turning.content !== content && (!content.id || turning.content.id !== content.id))) return content.scrollLeft;
  const { to } = turning;
  turning = undefined;
  return to;
}

// stopTurning is for when something else scrolls: turn then counts from there.
export function stopTurning(): void {
  turning = undefined;
}

// settle is for the end of a scroll, however it was done: with the scrollbar,
// the triangles, the arrow keys or a touchpad. If the columns flow, they come to
// rest at the edge of one.
export function settle(content: HTMLElement, flowing: boolean): void {
  if (turning?.content === content) turning = undefined;
  if (!flowing) return;
  const to = edge(content, content.scrollLeft);
  if (Math.abs(to - content.scrollLeft) > 1) content.scrollTo({ left: to, behavior: "smooth" });
}

const arrowWidth = 20; // of a triangle beside flowing columns, as in input.css and memo.html

// placeArrows shows a triangle (data-cols-more, in box) on either side of the
// columns if there are more in that direction, with its middle at the height
// given, in box. show is false if there is to be none.
export function placeArrows(box: HTMLElement, content: HTMLElement, middle: number, show: boolean): void {
  for (const arrow of box.querySelectorAll<HTMLElement>("[data-cols-more]")) {
    const left = arrow.dataset.colsMore === "left";
    const more = left ? content.scrollLeft > 1 : content.scrollLeft < endOf(content) - 1;
    arrow.hidden = !show || !more;
    if (arrow.hidden) continue;
    arrow.style.top = `${middle}px`;
    arrow.style.left = `${left ? content.offsetLeft - arrowWidth : content.offsetLeft + content.offsetWidth}px`;
  }
}
