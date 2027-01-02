// The two areas of a maximised memo that is split (split.ts). The left one is the
// memo itself: its text, contents and buttons, as without a split. The right one
// (data-area) is an element in the memo with copies of those. What lays out or
// scrolls a memo's text takes either, here called a pane.

const paneSelector = "[data-area], [data-memo]";

// paneOf returns the pane that the target of an event is in: for the header and
// the composer, the memo.
export function paneOf(target: EventTarget | null | undefined): HTMLElement | null {
  return target instanceof Element ? target.closest<HTMLElement>(paneSelector) : null;
}

// memoOf returns the memo that the pane belongs to, or is.
export const memoOf = (pane: HTMLElement) => pane.closest<HTMLElement>("[data-memo]") ?? pane;

// areaOf returns the right area of the memo, if it is split.
export const areaOf = (memo: Element) => memo.querySelector<HTMLElement>(":scope > [data-area]");

export const isArea = (pane: Element) => pane.matches("[data-area]");

// panesOf returns the memo, and its right area if it is split.
export function panesOf(memo: HTMLElement): HTMLElement[] {
  const area = areaOf(memo);
  return area ? [memo, area] : [memo];
}

// activePane returns the pane of the memo that was used last.
export function activePane(memo: HTMLElement): HTMLElement {
  return (memo.hasAttribute("data-right-active") && areaOf(memo)) || memo;
}
