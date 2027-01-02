// "Add Memo" in the menu on the canvas's background: a card in which the user
// writes what a new memo should be about (memo-draft in memo.html). Sending it is
// an input on the idea that says where the memo goes; then a placeholder from the
// server takes the card's place. Until then only the browser knows of the card,
// as of any draft.

import { clickedAt, linkFrom } from "./canvasmenu.js";
import { composeAll } from "./composer.js";
import { refreshed } from "./usermemo.js";

const template = document.getElementById("memo-draft") as HTMLTemplateElement | null;
let count = 0;

const cardAt = (target: EventTarget | null) => (target instanceof Element ? target.closest<HTMLElement>("[data-memo-draft]") : null);
const cards = () => document.querySelectorAll<HTMLElement>("[data-memo-draft]");
const sending = (card: HTMLElement) => card.querySelector("form[data-sending]") !== null;
const empty = (card: HTMLElement) => !sending(card) && !card.querySelector("form[data-draft]");

// freePlace returns the place nearest to p that has room for a memo.
async function freePlace(url: string, p: { x: number; y: number }): Promise<{ x: number; y: number }> {
  try {
    const query = new URLSearchParams({ x: String(p.x), y: String(p.y) });
    const res = await fetch(`${url}?${query}`, { signal: AbortSignal.timeout(2000) });
    if (!res.ok) return p;
    const place = (await res.json()) as { X: number; Y: number };
    return { x: place.X, y: place.Y };
  } catch {
    return p; // sending says if the app is gone
  }
}

async function add(url: string): Promise<void> {
  const from = linkFrom();
  const place = await freePlace(url, clickedAt());
  const copy = document.importNode(template!.content, true);
  const card = copy.querySelector<HTMLElement>("[data-memo-draft]")!;
  // There may be several cards, so their IDs must differ.
  count++;
  for (const el of card.querySelectorAll("[id]")) el.id += `-${count}`;
  for (const el of card.querySelectorAll("[popovertarget]")) {
    el.setAttribute("popovertarget", `${el.getAttribute("popovertarget")}-${count}`);
  }
  // The canvas only reaches as far as the memos do. Beyond its start, the card
  // could not be scrolled to, so it waits at the edge; its placeholder makes room.
  const canvas = document.getElementById("canvas")!;
  const start = (name: string) => -(Number.parseFloat(canvas.style.getPropertyValue(name)) || 0);
  card.style.setProperty("--x", String(Math.max(place.x, start("--canvas-left"))));
  card.style.setProperty("--y", String(Math.max(place.y, start("--canvas-top"))));
  card.querySelector<HTMLInputElement>("input[name=x]")!.value = String(place.x);
  card.querySelector<HTMLInputElement>("input[name=y]")!.value = String(place.y);
  card.querySelector<HTMLInputElement>("input[name=link_to]")!.value = from;
  canvas.append(card);
  if (from) drawLink(from, card);
  composeAll(card);
  card.scrollIntoView({ block: "nearest", inline: "nearest" });
  card.querySelector<HTMLElement>(".ql-editor")!.focus({ preventScroll: true });
}

// drawLink draws a link from a memo to the card, for as long as both are there.
// live.ts keeps it between them.
function drawLink(from: string, card: HTMLElement): void {
  card.id = `memo-draft-${count}`;
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.classList.add("canvas-links");
  const path = document.createElementNS(svg.namespaceURI, "path") as SVGPathElement;
  path.classList.add("link");
  Object.assign(path.dataset, { from, to: card.id, pending: "" });
  svg.append(path);
  document.getElementById("backdrop")!.after(svg); // below the memos
  const canvas = card.parentElement!;
  const gone = new MutationObserver(() => {
    if (card.isConnected && document.getElementById(from)) return;
    svg.remove();
    gone.disconnect();
  });
  gone.observe(canvas, { childList: true });
  document.dispatchEvent(new Event("links:added"));
}

document.addEventListener("click", (e) => {
  if (!(e.target instanceof Element)) return;
  const item = e.target.closest<HTMLElement>("[data-add-memo]");
  if (item) return void add(item.dataset.addMemo!);
  const card = e.target.closest("[data-discard]") && cardAt(e.target);
  if (!card || sending(card)) return;
  if (empty(card) || confirm("Discard this memo? What you wrote is lost.")) card.remove();
});

// An empty card closes with Escape, and with a press elsewhere.
document.addEventListener("keydown", (e) => {
  const card = e.key === "Escape" && !e.isComposing && cardAt(e.target);
  if (card && empty(card)) card.remove();
});
document.addEventListener("pointerdown", (e) => {
  const pressed = cardAt(e.target);
  for (const card of cards()) if (card !== pressed && empty(card)) card.remove();
});

// Once it is sent, the card stays, with its text, until its placeholder is there.
document.addEventListener("composer:sent", async (e) => {
  const card = cardAt(e.target);
  if (!card) return;
  e.preventDefault();
  card.inert = true;
  const placeholders = () => [...document.querySelectorAll<HTMLElement>("[data-new-memo]")];
  const known = new Set(placeholders().map((el) => el.id));
  await refreshed();
  card.remove();
  // It may be elsewhere, if the card waited at the edge.
  placeholders().find((el) => !known.has(el.id))?.scrollIntoView({ block: "nearest", inline: "nearest" });
});
