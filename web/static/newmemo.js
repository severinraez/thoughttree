// "Add Memo" in the menu on the background: a card in which the user writes what
// a new memo should be about. Sending it is an input on the idea that says where
// the memo goes, and a placeholder from the server takes the card's place. Until
// then only the browser knows of the card, as of any draft.
import { composeAll } from "./composer.js";
import { clickedAt, refreshed } from "./usermemo.js";
const template = document.getElementById("memo-draft");
const canvas = document.getElementById("canvas");
let drafts = 0; // how many there have been
// open puts a card at the place nearest to the click that has room for a memo.
async function open(url) {
    const { x, y } = clickedAt();
    let place = { X: x, Y: y };
    try {
        const res = await fetch(`${url}?${new URLSearchParams({ x: String(x), y: String(y) })}`, { signal: AbortSignal.timeout(2000) });
        if (res.ok)
            place = (await res.json());
    }
    catch {
        // It opens where the click was. Sending says if the app is gone.
    }
    const card = document.importNode(template.content, true).querySelector("[data-memo-draft]");
    // There may be several cards, so their IDs must differ.
    drafts++;
    for (const el of card.querySelectorAll("[id]"))
        el.id += `-${drafts}`;
    for (const el of card.querySelectorAll("[popovertarget]"))
        el.setAttribute("popovertarget", `${el.getAttribute("popovertarget")}-${drafts}`);
    // The canvas only reaches as far as the memos do. Beyond its start, the card
    // could not be scrolled to, so it waits at the edge; its placeholder makes room.
    const start = (name) => -(Number.parseFloat(canvas.style.getPropertyValue(name)) || 0);
    card.style.setProperty("--x", String(Math.max(place.X, start("--canvas-left"))));
    card.style.setProperty("--y", String(Math.max(place.Y, start("--canvas-top"))));
    card.querySelector("input[name=x]").value = String(place.X);
    card.querySelector("input[name=y]").value = String(place.Y);
    canvas.append(card);
    composeAll(card);
    card.scrollIntoView({ block: "nearest", inline: "nearest" });
    card.querySelector(".ql-editor").focus({ preventScroll: true });
}
const cardOf = (target) => (target instanceof Element ? target.closest("[data-memo-draft]") : null);
const isEmpty = (card) => !card.querySelector("form[data-draft], form[data-sending]");
document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element))
        return;
    const add = e.target.closest("[data-new-memo-draft]");
    if (add) {
        document.getElementById("canvas-menu")?.hidePopover();
        void open(add.dataset.newMemoDraft);
        return;
    }
    const card = e.target.closest("[data-discard-draft]") && cardOf(e.target);
    if (!card || card.querySelector("form[data-sending]"))
        return;
    if (isEmpty(card) || confirm("Discard this memo? What you wrote is lost."))
        card.remove();
});
// An empty card closes with Escape, and with a press elsewhere.
document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.isComposing)
        return;
    const card = cardOf(e.target);
    if (card && isEmpty(card))
        card.remove();
});
document.addEventListener("pointerdown", (e) => {
    const pressed = cardOf(e.target);
    for (const card of document.querySelectorAll("[data-memo-draft]")) {
        if (card !== pressed && isEmpty(card))
            card.remove();
    }
});
// Once it is sent, the card stays until its placeholder is there.
document.addEventListener("composer:sent", (e) => {
    const card = cardOf(e.target);
    if (!card)
        return;
    e.preventDefault();
    card.inert = true;
    const known = new Set([...document.querySelectorAll("[data-new-memo]")].map((el) => el.id));
    void refreshed().then(() => {
        card.remove();
        // Where it is now, should the card have waited at the edge.
        const added = [...document.querySelectorAll("[data-new-memo]")].find((el) => !known.has(el.id));
        added?.scrollIntoView({ block: "nearest", inline: "nearest" });
    });
});
