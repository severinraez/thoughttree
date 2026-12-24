// Copy buttons: each code block in a memo's text, and in the inputs on a memo,
// gets a button in its top right corner that puts its code on the clipboard,
// as plain text, as it was written. Diagrams are images by then (diagram.ts)
// and get none. Each heading that links can lead to (chapter.go) gets one behind
// it that copies the URL of its chapter.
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

const linkIcon =
  '<svg viewBox="0 0 16 16" class="fill-none stroke-current" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6.8 9.2a2.7 2.7 0 0 0 3.8 0l2.3-2.3a2.7 2.7 0 0 0-3.8-3.8l-1 1M9.2 6.8a2.7 2.7 0 0 0-3.8 0L3.1 9.1a2.7 2.7 0 0 0 3.8 3.8l1-1"/></svg>';

const codeButton = { name: "data-copy-code", label: "Copy code", icon: copyIcon };
const chapterButton = { name: "data-copy-chapter", label: "Copy the link to this chapter", icon: linkIcon };

function newButton(of: Element, { name, label, icon }: typeof codeButton): HTMLButtonElement {
  const button = of.ownerDocument.createElement("button");
  button.setAttribute("type", "button");
  button.setAttribute(name, "");
  button.setAttribute("title", label);
  button.setAttribute("aria-label", label);
  button.innerHTML = icon;
  return button;
}

// prepareCopyButtons gives the code blocks and headings in root, a document or
// a memo, a copy button, if they have none yet.
export function prepareCopyButtons(root: ParentNode): void {
  for (const pre of root.querySelectorAll<HTMLElement>(selector)) {
    if (pre.querySelector(":scope > button[data-copy-code]")) continue;
    pre.prepend(newButton(pre, codeButton));
  }
  for (const heading of root.querySelectorAll<HTMLElement>("[data-memo] [data-content] [data-chapter]")) {
    if (heading.querySelector(":scope > button[data-copy-chapter]")) continue;
    heading.append(newButton(heading, chapterButton));
  }
}

// stripCopyButtons removes all copy buttons, also those of memo chips, from a
// copy of a memo's text, and leaves only the link of file chips.
export function stripCopyButtons(copy: ParentNode): void {
  for (const chip of copy.querySelectorAll(".memo-chip")) plainFileChip(chip);
  for (const button of copy.querySelectorAll("button[data-copy-code], button[data-copy-chapter], button[data-copy-memo]")) button.remove();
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
  const button = e.target.closest<HTMLButtonElement>("button[data-copy-code], button[data-copy-chapter]");
  if (!button) return;
  const kind = button.hasAttribute("data-copy-code") ? codeButton : chapterButton;
  const text = kind === codeButton ? button.parentElement?.querySelector(":scope > code")?.textContent : chapterURL(button);
  if (text == null) return;
  e.preventDefault();
  navigator.clipboard.writeText(text).then(
    () => feedback(button, kind, "Copied", doneIcon),
    (err: unknown) => {
      console.error(err);
      feedback(button, kind, "Could not copy", kind.icon);
    },
  );
});

// chapterURL returns the address of the chapter whose heading has the button.
function chapterURL(button: Element): string | undefined {
  const memo = button.closest("[data-memo]")?.id;
  const slug = button.closest<HTMLElement>("[data-chapter]")?.dataset.chapter;
  return memo && slug ? new URL(`#${memo}/${encodeURIComponent(slug)}`, location.href).href : undefined;
}

// feedback shows on the button for a moment that its text was copied, or not.
// The page may be updated meanwhile and the button replaced; then it is gone
// with it.
function feedback(button: HTMLButtonElement, kind: typeof codeButton, label: string, icon: string): void {
  button.setAttribute("title", label);
  button.setAttribute("aria-label", label);
  button.setAttribute("data-copied", label === "Copied" ? "ok" : "failed");
  button.innerHTML = icon;
  setTimeout(() => {
    button.setAttribute("title", kind.label);
    button.setAttribute("aria-label", kind.label);
    button.removeAttribute("data-copied");
    button.innerHTML = kind.icon;
  }, 1500);
}
