// The runner selects under the composers (select[data-runner]): the runner
// the user chooses for a message. The dot before a select shows the chosen
// runner's colour, from the option's data-dot.
//
// Under a memo, the choice stays for the next messages, until the user chooses
// another: it is kept in the browser, for each memo. The idea composer's
// select (data-once) goes back to its preset once its message is sent.
//
// The rows are live, so that a change of the idea's runners reaches them, and
// a live update replaces a row whose dot shows another runner than the
// preset. The choice is put back afterwards.

// The runner chosen in each select, by its storage key; undefined if none was.
// Read from storage on first use.
const chosen = new Map<string, string | undefined>();

const storageKey = (select: HTMLSelectElement) => `runner:${location.pathname}:${select.id}`;
const once = (select: HTMLSelectElement) => select.hasAttribute("data-once");

function choiceOf(select: HTMLSelectElement): string | undefined {
  const k = storageKey(select);
  if (!chosen.has(k)) {
    let stored: string | null = null;
    try {
      if (!once(select)) stored = localStorage.getItem(k);
    } catch {
      // Storage is off: nothing is chosen.
    }
    chosen.set(k, stored ?? undefined);
  }
  return chosen.get(k);
}

// choose keeps the select's value as the user's choice, also if it is the
// preset: a memo's preset changes when an agent on another runner writes it.
function choose(select: HTMLSelectElement): void {
  const k = storageKey(select);
  chosen.set(k, select.value);
  if (once(select)) return;
  try {
    localStorage.setItem(k, select.value);
  } catch {
    // Storage is off or full: the choice lasts until the page is left.
  }
}

// show makes the dot follow the select's value.
function show(select: HTMLSelectElement): void {
  const row = select.closest("[data-runner-row]");
  const option = select.selectedOptions[0];
  const dot = row?.querySelector<HTMLElement>("[data-runner-dot]");
  if (dot) {
    for (const o of select.options) if (o.dataset.dot) dot.classList.remove(o.dataset.dot);
    if (option?.dataset.dot) dot.classList.add(option.dataset.dot);
  }
}

// resetRunner sets a select back to its preset once its message is sent.
export function resetRunner(select: HTMLSelectElement): void {
  for (const o of select.options) o.selected = o.defaultSelected;
  chosen.delete(storageKey(select));
  show(select);
}

function isRunner(el: EventTarget | null): el is HTMLSelectElement {
  return el instanceof HTMLSelectElement && el.hasAttribute("data-runner");
}

document.addEventListener("change", (e) => {
  if (!isRunner(e.target)) return;
  choose(e.target);
  show(e.target);
});

// restore puts the choices back that the idea allows. One it doesn't allow
// is kept, in case the idea allows it again; the select shows its preset.
function restore(): void {
  for (const select of document.querySelectorAll<HTMLSelectElement>("select[data-runner]")) {
    const runner = choiceOf(select);
    if (runner === undefined || ![...select.options].some((o) => o.value === runner)) continue;
    select.value = runner;
    show(select);
  }
}

restore();
document.addEventListener("live:refreshed", restore);
