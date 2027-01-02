// Splitting: a memo that is wide enough, maximised or not, can show its text in two
// areas side by side, which scroll separately. Each has a strip on top (data-strip) with the chapter it is
// in, which opens the contents for that area, and a button to close it.
//
// The left area is the memo's own text. The right one (data-area) has a copy of
// it, made again whenever an update replaces the original; the copies have no
// data-live, so that updates leave them alone, and other IDs. input.css places
// the areas, the strips and the divider in a grid, and live.ts lays out the text
// in both (layout). What the user changes in the text, such as the order of a table or
// the chapters collapsed, changes in both.
//
// The browser keeps which memos are split, and how wide the left area is. One that
// is too narrow for two areas, for example once it is shrunk, is not split until
// there is room again.
import { activePane, areaOf, memoOf, paneOf } from "./area.js";
import { copyPlace, movePlace } from "./place.js";
import { keepSideScroll } from "./table.js";
const dividerWidth = 9; // as in input.css
const keyStep = 0.02; // by how much an arrow key moves the divider
// An area is at least as wide as a card that was not resized (layout.CardWidth),
// also in input.css.
const narrowest = 320;
const least = 2 * narrowest + dividerWidth; // of a memo that is split
const clamp = (share, width) => {
    const min = narrowest / Math.max(1, width - dividerWidth);
    return Math.min(1 - min, Math.max(min, share));
};
// The share of the width that the left area has, for each memo that is split.
const shares = new Map(); // on this page, over storage
const keyOf = (memo) => `split:${location.pathname}:${memo.id}`;
function shareOf(memo) {
    const key = keyOf(memo);
    if (!shares.has(key)) {
        let share;
        try {
            const stored = Number(localStorage.getItem(key));
            if (stored > 0 && stored < 1)
                share = stored;
        }
        catch {
            // Storage is off.
        }
        shares.set(key, share);
    }
    return shares.get(key);
}
function setShare(memo, share) {
    shares.set(keyOf(memo), share);
    try {
        if (share === undefined)
            localStorage.removeItem(keyOf(memo));
        else
            localStorage.setItem(keyOf(memo), String(Math.round(share * 1e4) / 1e4));
    }
    catch {
        // Storage is off or full: the choice lasts until the page is left.
    }
}
// The right areas of memos shrunk or too narrow since, to come back as they were.
const kept = new WeakMap();
// The body that the one in an area was copied from.
const sources = new WeakMap();
// The panes of split memos whose contents are open. They cover the text, so that
// is not kept any longer.
const withContents = new WeakSet();
const bodyOf = (pane) => pane.querySelector(":scope > [data-scroll]");
// copyBody returns a copy of the memo's text and what is below it, for the area.
function copyBody(body) {
    const copy = body.cloneNode(true);
    for (const el of copy.querySelectorAll("[data-chapter-boxes]"))
        el.remove();
    for (const el of [copy, ...copy.querySelectorAll("[id], [data-live]")]) {
        if (el.id)
            el.id = `right-${el.id}`;
        el.removeAttribute("data-live");
    }
    return copy;
}
// refill gives the area the text that the memo has now, if it has another one,
// and reports whether it did. What is being read stays where it is, once
// the area is laid out.
function refill(memo, area) {
    const pill = memo.querySelector(":scope > [data-to-ends] > [id^=last-input]");
    const own = area.querySelector(":scope > [data-to-ends] > [data-pill-copy]");
    if (pill && own && pill.innerHTML !== own.innerHTML)
        own.innerHTML = pill.innerHTML;
    const source = bodyOf(memo);
    const old = bodyOf(area);
    if (!source || !old || sources.get(area) === source)
        return false;
    const copy = copyBody(source);
    sources.set(area, source);
    const { scrollTop } = old;
    const scrollLeft = old.querySelector("[data-content]")?.scrollLeft ?? 0;
    const scrollSideways = keepSideScroll(old);
    movePlace(area, old, copy);
    old.replaceWith(copy);
    scrollSideways(copy);
    copy.scrollTop = scrollTop;
    copy.querySelector("[data-content]").scrollLeft = scrollLeft;
    return true;
}
// newArea puts copies of the memo's parts in area, an empty one from the template
// in idea.html, and returns it.
function newArea(memo, area) {
    const body = bodyOf(memo);
    area.append(copyBody(body));
    sources.set(area, body);
    for (const part of memo.querySelectorAll(":scope > :is([data-cols-more], [data-to-ends], [data-toc])")) {
        const copy = part.cloneNode(true);
        copy.removeAttribute("id");
        for (const el of copy.querySelectorAll("[id]")) {
            if (el.id.startsWith("last-input"))
                el.setAttribute("data-pill-copy", "");
            el.removeAttribute("id");
            el.removeAttribute("data-live");
        }
        area.append(copy);
    }
    return area;
}
// setActive marks the pane as the one used last.
function setActive(pane) {
    const memo = memoOf(pane);
    const right = pane !== memo;
    if (memo.hasAttribute("data-right-active") === right)
        return false;
    memo.toggleAttribute("data-right-active", right);
    return true;
}
// changed tells what looks at each element of the texts, such as starter.ts.
const changed = () => document.dispatchEvent(new Event("split:changed"));
// syncSplit splits the memo, or takes the right area away, as it should be now,
// and reports whether it changed that. The caller lays the memo out after it.
export function syncSplit(memo) {
    const room = !memo.matches("[data-agent-memo]") && memo.clientWidth >= least;
    memo.toggleAttribute("data-split-room", room);
    const share = room ? shareOf(memo) : undefined;
    const area = areaOf(memo);
    if (share !== undefined)
        setWidth(memo, share);
    if ((share !== undefined) === (area !== null)) {
        if (!area || !refill(memo, area))
            return false;
        changed();
        return true;
    }
    if (area) {
        kept.set(memo, area);
        area.remove();
        for (const el of memo.querySelectorAll(":scope > :is([data-strip], [data-divider])"))
            el.remove();
        memo.removeAttribute("data-split");
        withContents.delete(memo);
        withContents.delete(area);
        changed();
        return true;
    }
    const template = document.querySelector("#split-parts");
    const body = bodyOf(memo);
    if (!template || !body)
        return false;
    const parts = document.importNode(template.content, true);
    const strip = parts.querySelector("[data-strip]");
    const divider = parts.querySelector("[data-divider]");
    const blank = parts.querySelector("[data-area]");
    const old = kept.get(memo);
    const next = old ?? newArea(memo, blank);
    body.before(strip);
    // After the parts of the memo itself, which are so the first that are found.
    memo.querySelector(":scope > [data-composer]").before(divider, next);
    memo.toggleAttribute("data-split", true);
    setWidth(memo, share);
    if (old)
        refill(memo, old);
    else
        copyPlace(memo, next);
    changed();
    return true;
}
// openSplit splits the memo, with the right area at the same place as the left.
function openSplit(memo) {
    kept.delete(memo);
    setShare(memo, 0.5);
    syncSplit(memo);
}
// closeSplit leaves only the text of one pane, which then has the whole width.
function closeSplit(memo, left) {
    if (left !== memo)
        copyPlace(left, memo);
    setShare(memo, undefined);
    syncSplit(memo);
    kept.delete(memo);
    memo.removeAttribute("data-right-active");
}
function setWidth(memo, share) {
    const now = clamp(share, memo.clientWidth);
    memo.style.setProperty("--split", String(share));
    memo.querySelector(":scope > [data-divider]")?.setAttribute("aria-valuenow", String(Math.round(now * 100)));
}
// contentsOpen reports whether the contents of a pane of a split memo are open.
export const contentsOpen = (pane) => withContents.has(pane);
export function openContents(pane, open) {
    if (open)
        withContents.add(pane);
    else
        withContents.delete(pane);
}
// startSplit handles the buttons and the divider. layout lays out both areas of a
// memo, show the parts of one that depend on which was used last, and goTo goes to
// the chapter that an entry of the contents is for, in the given pane.
export function startSplit(layout, show, goTo) {
    const use = (target) => {
        const pane = paneOf(target);
        if (!pane || !(target instanceof Element))
            return;
        const memo = memoOf(pane);
        // The header, the composer and the divider are of both.
        if (!areaOf(memo) || (pane === memo && target.closest("header, [data-composer], [data-divider], [data-zoom]")))
            return;
        if (setActive(pane))
            for (const p of [memo, areaOf(memo)])
                show(p);
    };
    for (const type of ["pointerdown", "focusin", "wheel"]) {
        document.addEventListener(type, (e) => use(e.target), { capture: true, passive: true });
    }
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const pane = paneOf(e.target);
        const memo = pane && memoOf(pane);
        if (!memo)
            return;
        const area = areaOf(memo);
        if (e.target.closest("[data-split-toggle]")) {
            if (!memo.hasAttribute("data-split-room"))
                return; // the button says so
            if (area)
                closeSplit(memo, activePane(memo));
            else
                openSplit(memo);
        }
        else if (area && e.target.closest("[data-area-close]")) {
            closeSplit(memo, pane === memo ? area : memo);
        }
        else {
            const entry = e.target.closest("[data-toc-beside]")?.parentElement?.querySelector("[data-toc-entry]");
            if (!entry)
                return;
            if (!area)
                openSplit(memo);
            openContents(memo, false);
            const right = areaOf(memo);
            if (!right)
                return;
            setActive(right);
            layout(memo);
            goTo(entry, right, area ? "smooth" : "instant");
            return;
        }
        layout(memo);
        // The button that had the focus may be gone.
        if (document.activeElement === document.body) {
            memo.querySelector("[data-split-toggle]")?.focus({ preventScroll: true });
        }
    });
    // The button of a memo too narrow to split says on hover whether maximising
    // it would help.
    for (const type of ["pointerover", "focusin"]) {
        document.addEventListener(type, (e) => {
            const button = e.target instanceof Element ? e.target.closest("[data-split-toggle]") : null;
            const memo = button?.closest("[data-memo]");
            const view = memo?.closest("main");
            if (!memo || !view)
                return;
            // The margins and borders of a maximised memo, as in input.css.
            const edge = Number.parseFloat(getComputedStyle(memo).getPropertyValue("--bar-edge")) || 0;
            const rem = Number.parseFloat(getComputedStyle(document.documentElement).fontSize);
            const most = view.getBoundingClientRect().width - edge * rem - 14;
            memo.toggleAttribute("data-split-never", most < least);
        });
    }
    const dividerAt = (target) => target instanceof Element ? target.closest("[data-divider]") : null;
    document.addEventListener("pointerdown", (e) => {
        const divider = dividerAt(e.target);
        const memo = divider && memoOf(divider);
        if (!divider || !memo || !e.isPrimary || e.button !== 0)
            return;
        e.preventDefault(); // selects no text
        divider.focus({ preventScroll: true });
        divider.setPointerCapture(e.pointerId);
        const from = shareOf(memo) ?? 0.5;
        const start = clamp(from, memo.clientWidth);
        const scale = memo.getBoundingClientRect().width / memo.offsetWidth || 1; // the canvas may be zoomed
        let share = from;
        let moved = false;
        let frame;
        const stop = new AbortController();
        const { signal } = stop;
        const draw = () => {
            frame = undefined;
            if (!memo.isConnected || !areaOf(memo))
                return;
            setWidth(memo, share);
            layout(memo);
        };
        const end = (keep) => {
            if (signal.aborted)
                return;
            stop.abort();
            divider.removeAttribute("data-dragging");
            if (frame !== undefined)
                cancelAnimationFrame(frame);
            if (!moved)
                return;
            if (!keep)
                share = from;
            else
                setShare(memo, share);
            draw();
        };
        divider.addEventListener("pointermove", (m) => {
            if (!moved && Math.abs(m.clientX - e.clientX) < 3)
                return; // a click
            moved = true;
            divider.toggleAttribute("data-dragging", true);
            share = clamp(start + (m.clientX - e.clientX) / scale / (memo.clientWidth - dividerWidth), memo.clientWidth);
            frame ??= requestAnimationFrame(draw);
        }, { signal });
        divider.addEventListener("pointerup", () => end(true), { signal });
        divider.addEventListener("lostpointercapture", () => end(false), { signal });
        // Escape cancels, and does not shrink the memo.
        window.addEventListener("keydown", (k) => {
            if (k.key !== "Escape")
                return;
            k.stopPropagation();
            end(false);
        }, { capture: true, signal });
    });
    // move puts the divider elsewhere, for good.
    function move(divider, share) {
        const memo = memoOf(divider);
        share = clamp(share, memo.clientWidth);
        setShare(memo, share);
        setWidth(memo, share);
        layout(memo);
    }
    document.addEventListener("dblclick", (e) => {
        const divider = dividerAt(e.target);
        if (divider)
            move(divider, 0.5);
    });
    document.addEventListener("keydown", (e) => {
        const divider = dividerAt(e.target);
        if (!divider || e.ctrlKey || e.metaKey || e.altKey)
            return;
        const memo = memoOf(divider);
        const now = clamp(shareOf(memo) ?? 0.5, memo.clientWidth);
        const to = { ArrowLeft: now - keyStep, ArrowRight: now + keyStep, Home: 0, End: 1 }[e.key];
        if (to === undefined)
            return;
        e.preventDefault(); // nor does it turn the columns
        move(divider, to);
    });
}
