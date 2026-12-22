// Copy buttons: each code block in a memo's text, and in the inputs on a memo,
// gets a button in its top right corner that puts its code on the clipboard,
// as plain text, as it was written. Diagrams are images by then (diagram.ts)
// and get none.
//
// The button is added in the browser, not by the server, so that the
// sanitizer stays strict and the Markdown of a memo knows nothing of it. Like
// the chevrons of fold.ts, live.ts adds the buttons to a fetched page too, so
// that it compares equal, and strips them from a copy of the text.

const selector = ":is([data-content], .input-text) pre:has(> code)";

const copyIcon =
  '<svg viewBox="0 0 16 16" class="fill-none stroke-current" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M10.5 3.5v-.5a1.5 1.5 0 0 0-1.5-1.5H4A1.5 1.5 0 0 0 2.5 3v5A1.5 1.5 0 0 0 4 9.5h.5"/></svg>';
const doneIcon =
  '<svg viewBox="0 0 16 16" class="fill-none stroke-current" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 8.5l3 3 7-7"/></svg>';

// prepareCopyButtons gives the code blocks in root, a document or a memo,
// a copy button, if they have none yet.
export function prepareCopyButtons(root: ParentNode): void {
  for (const pre of root.querySelectorAll<HTMLElement>(selector)) {
    if (pre.querySelector(":scope > button[data-copy-code]")) continue;
    const button = pre.ownerDocument.createElement("button");
    button.setAttribute("type", "button");
    button.setAttribute("data-copy-code", "");
    button.setAttribute("title", "Copy code");
    button.setAttribute("aria-label", "Copy code");
    button.innerHTML = copyIcon;
    pre.prepend(button);
  }
}

// stripCopyButtons removes the copy buttons, also those of memo chips, from a
// copy of a memo's text, and leaves only the link of file chips.
export function stripCopyButtons(copy: ParentNode): void {
  for (const chip of copy.querySelectorAll(".memo-chip")) plainFileChip(chip);
  for (const button of copy.querySelectorAll("button[data-copy-code], button[data-copy-memo]")) button.remove();
}

// plainFileChip replaces the chip of a file (filechip.go), or the part of one
// that was selected, by a plain link with the file's whole name. It reports
// whether the chip was one.
export function plainFileChip(chip: Element): boolean {
  const href = chip.querySelector(".memo-ref-file, .memo-download")?.getAttribute("href");
  if (!href) return false;
  const link = chip.ownerDocument.createElement("a");
  link.setAttribute("href", href);
  link.textContent = href.slice(href.lastIndexOf("/") + 1).replace(/^[0-9a-f]{8}-/, ""); // without the ID
  chip.replaceWith(link);
  return true;
}

document.addEventListener("click", (e) => {
  if (!(e.target instanceof Element)) return;
  const button = e.target.closest<HTMLButtonElement>("button[data-copy-code]");
  const code = button?.parentElement?.querySelector(":scope > code");
  if (!button || !code) return;
  e.preventDefault();
  navigator.clipboard.writeText(code.textContent ?? "").then(
    () => feedback(button, "Copied", doneIcon),
    (err: unknown) => {
      console.error(err);
      feedback(button, "Could not copy", copyIcon);
    },
  );
});

// feedback shows on the button for a moment that the code was copied, or not.
// The page may be updated meanwhile and the button replaced; then it is gone
// with it.
function feedback(button: HTMLButtonElement, label: string, icon: string): void {
  button.setAttribute("title", label);
  button.setAttribute("aria-label", label);
  button.setAttribute("data-copied", label === "Copied" ? "ok" : "failed");
  button.innerHTML = icon;
  setTimeout(() => {
    button.setAttribute("title", "Copy code");
    button.setAttribute("aria-label", "Copy code");
    button.removeAttribute("data-copied");
    button.innerHTML = copyIcon;
  }, 1500);
}
