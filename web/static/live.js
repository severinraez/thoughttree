// The idea page: live updates, the canvas with its memos, and the session bar
// with its transcripts.
import { activePane, areaOf, isArea, memoOf, panesOf, paneOf } from "./area.js";
import { chapterInView, flashChapter, headingOf, prepareChapters } from "./chapter.js";
import { edge, endTurn, placeArrows, restsAt, settle, step, stopTurning, turn, turnTo } from "./columns.js";
import { offerLinked, onBackground } from "./canvasmenu.js";
import { composeAll, pauseComposers } from "./composer.js";
import { prepareCopyButtons, stripCopyButtons } from "./copy.js";
import { lightImage, showDiagrams, stripDiagramButtons } from "./diagram.js";
import { prepareFileLinks, stripFileLinks } from "./filelink.js";
import { prepareKeep, stripKeep } from "./keep.js";
import { prepareFolds, stripFolds, unfold, unfoldTo } from "./fold.js";
import { prepareInactive } from "./inactive.js";
import { flowing, forgetPlace, keepPlace, movePlace } from "./place.js";
import "./badges.js";
import { closeSettings } from "./settings.js";
import { closeSidebar, coveredBySidebar } from "./sidebar.js";
import "./slide.js";
import { contentsOpen, openContents, startSplit, syncSplit } from "./split.js";
import "./selection.js";
import { prepareSorting, stripSorting } from "./sort.js";
import { measureClips } from "./clip.js";
import { prepareStarters } from "./starter.js";
import { keepSideScroll, placeHeads, placeTables, prepareTables, stripTables, wideTables } from "./table.js";
import { startTrail } from "./trail.js";
import "./newmemo.js";
import "./usermemo.js";
import { startWallpaper } from "./wallpaper.js";
import { placeWide, prepareWide, stripWide, wideParts, wideReach } from "./wide.js";
// The measures of a memo's composer over its text, which are set on the memo
// further below. The server does not know them, so updates keep them.
const barProperties = ["--bar-right", "--bar-bottom", "--bar-cover"];
// Live updates: on each "change" event from the server, fetch the page again
// and take over what changed. Elements marked data-live are replaced as a
// whole, data-memo marks the memo cards. The composers are never touched, so
// drafts, their undo history, the cursor and the focus stay.
//
// Only a visible page listens for changes. Over HTTP/1.1, which is all a
// browser speaks to http://localhost, it allows six connections to the app,
// for all its tabs together. Each event stream holds one for good, so with six
// tabs open the fetch of the page would wait forever and updates would stop.
// A page that becomes visible again catches up, as on any reconnect.
//
// hold stops the updates, so that nothing on the page changes, until the
// function it returns is called.
const live = (() => {
    const url = document.querySelector("[data-events]")?.dataset.events;
    const canvas = document.getElementById("canvas");
    if (!url || !canvas)
        return undefined;
    let holds = 0; // how many are in force
    let held = 0; // how many there have been
    let timer;
    let refreshing = Promise.resolve();
    const schedule = () => {
        clearTimeout(timer);
        // One after the other, so that an older page never replaces a newer one.
        // A refresh that fails must not stop the ones after it.
        timer = window.setTimeout(() => (refreshing = refreshing.then(refresh).catch((err) => console.error("live update:", err))), 200);
    };
    let events;
    function listen(on) {
        if (!on) {
            events?.close();
            events = undefined;
            return;
        }
        if (events)
            return;
        events = new EventSource(url);
        events.addEventListener("change", schedule);
        // Connected, for the first time or again: we may have missed changes before.
        events.addEventListener("open", schedule);
    }
    document.addEventListener("visibilitychange", () => listen(!document.hidden));
    document.addEventListener("live:refresh", schedule);
    listen(!document.hidden);
    function hold() {
        holds++;
        held++;
        return () => {
            holds--;
            schedule(); // we may have missed changes
        };
    }
    async function refresh() {
        if (holds > 0)
            return;
        const before = held;
        let doc;
        try {
            // Should the fetch hang all the same, a later one gets its turn.
            const res = await fetch(location.pathname, {
                headers: { Accept: "text/html" },
                signal: AbortSignal.timeout(10_000),
            });
            if (!res.ok)
                return;
            doc = new DOMParser().parseFromString(await res.text(), "text/html");
        }
        catch (err) {
            // The app is gone: the event stream reconnects once it is back, and
            // that refreshes. A timeout gets no such second chance, so try again.
            if (err instanceof DOMException && err.name === "TimeoutError" && !document.hidden)
                schedule();
            return;
        }
        if (before !== held)
            return; // held since: the page may be out of date
        const nextCanvas = doc.getElementById("canvas");
        if (!nextCanvas)
            return;
        // Diagrams already drawn, headings in boxes and folded, the chapter highlighted, code
        // blocks with their copy buttons, tables sorted and wide ones in their boxes,
        // long starters with their "Show all", links to source code as the user
        // chose, and inactive agents shown, so that what has them compares equal.
        showDiagrams(doc);
        prepareKeep(doc);
        prepareFolds(doc);
        prepareChapters(doc);
        prepareCopyButtons(doc);
        prepareSorting(doc);
        prepareTables(doc);
        prepareWide(doc);
        prepareStarters(doc);
        prepareFileLinks(doc);
        prepareInactive(doc);
        const focusID = document.activeElement?.id;
        if (document.title !== doc.title)
            document.title = doc.title; // the idea was renamed
        keepView(() => copyAttributes(canvas, nextCanvas));
        for (const card of canvas.querySelectorAll("[data-memo]")) {
            const next = doc.getElementById(card.id);
            if (next)
                copyAttributes(card, next);
            else
                card.remove();
        }
        for (const el of document.querySelectorAll("[data-live]")) {
            const next = doc.getElementById(el.id);
            // Leave what has not changed alone, with its selection and animations.
            // So is what the user writes in: see composer.ts, which asks for a
            // refresh once it is done.
            if (next && !el.isEqualNode(next) && !el.querySelector("[data-card-editor]"))
                replace(el, next);
        }
        for (const next of nextCanvas.querySelectorAll("[data-memo]")) {
            if (document.getElementById(next.id))
                continue;
            const card = document.importNode(next, true);
            canvas.append(card);
            composeAll(card);
        }
        // The composers are not replaced, so they learn from the session bar
        // whether the agents are being reset.
        pauseComposers(document.querySelector("[data-resetting]") !== null);
        if (focusID && document.activeElement === document.body) {
            document.getElementById(focusID)?.focus({ preventScroll: true });
        }
        document.dispatchEvent(new Event("live:refreshed"));
    }
    // keepView lets change give the canvas another size, and keeps what is in view
    // in its place in the window: it scrolls by as much as the canvas now begins
    // further out or in. If the canvas no longer reaches as far as the view, it
    // keeps the room that takes, until a refresh after the user has scrolled away.
    // After fitCanvas, it takes just the size it is given.
    function keepView(change) {
        const view = canvas.closest("main");
        const before = { ...originOf(canvas), ...extentOf(canvas) };
        const { scrollLeft, scrollTop, clientWidth, clientHeight } = view;
        change();
        if (fit || !canvas.matches(".canvas")) {
            fit = false;
            return;
        }
        const z = zoom.level();
        // Along one axis: how far the canvas reaches beyond position 0, its size
        // from there, and where the view scrolls to.
        const keep = (reach, size, oldReach, oldSize, scroll, client) => {
            const start = Math.max(reach, Math.ceil(oldReach - scroll / z));
            const to = scroll + (start - oldReach) * z;
            const room = Math.min(oldSize + oldReach - start, Math.ceil((to + client) / z) - start);
            return { start, size: Math.max(size, room), to };
        };
        const now = { ...originOf(canvas), ...extentOf(canvas) };
        const h = keep(now.x, now.w, before.x, before.w, scrollLeft, clientWidth);
        const v = keep(now.y, now.h, before.y, before.h, scrollTop, clientHeight);
        setCanvas(canvas, { x: h.start, y: v.start, w: h.size, h: v.size });
        if (Math.abs(view.scrollLeft - h.to) >= 1 || Math.abs(view.scrollTop - v.to) >= 1) {
            view.scrollTo({ left: h.to, top: v.to, behavior: "instant" });
        }
    }
    // fitCanvas has the next refresh keep no room that the memos don't need, for
    // when the view is about to go elsewhere.
    let fit = false;
    const fitCanvas = () => {
        fit = true;
    };
    // replace puts a copy of next in the place of el, scrolled like el.
    function replace(el, next) {
        const copy = document.importNode(next, true);
        // Read before el loses its images.
        const scrolled = [el, ...el.querySelectorAll("[data-scroll]")].map(({ id, scrollTop, scrollLeft }) => ({
            id,
            scrollTop,
            scrollLeft,
        }));
        // Keep images that are loaded: new ones have no height at first, so the
        // scroll position could not be set.
        const images = [...el.querySelectorAll("img")];
        for (const img of copy.querySelectorAll("img")) {
            const i = images.findIndex((old) => old.isEqualNode(img));
            if (i >= 0)
                img.replaceWith(...images.splice(i, 1));
        }
        const scrollSideways = keepSideScroll(el);
        const memo = el.closest("[data-memo]");
        if (memo)
            movePlace(memo, el, copy); // laid out again below, which puts the text back there
        el.replaceWith(copy);
        scrollSideways(copy);
        for (const { id, ...position } of scrolled) {
            Object.assign(document.getElementById(id) ?? {}, position);
        }
        // Carry on with the animations instead of starting them again.
        for (const animation of copy.getAnimations({ subtree: true }))
            animation.startTime = 0;
    }
    // copyAttributes gives el the attributes of next, except for those the
    // server does not know about: which memo is maximised or focused last, how a memo's text is
    // put in columns and whether all its inputs are shown.
    const local = [
        "data-maximised",
        "data-focused",
        "data-file-over",
        "data-editing",
        "data-fits",
        "data-columns-off",
        "data-cols",
        "data-cols-room",
        "data-cols-flow",
        "data-wide",
        "data-has-toc",
        "data-toc-open",
        "data-flash",
        "data-pointed",
        "data-all-inputs",
        "data-split",
        "data-split-room",
        "data-split-never",
        "data-right-active",
    ];
    function copyAttributes(el, next) {
        // Without these, a memo scrolled to its end would jump (see barProperties).
        const bar = [...barProperties, "--ends-cover", "--split"].map((name) => [name, el.style.getPropertyValue(name)]);
        for (const name of el.getAttributeNames()) {
            if (!next.hasAttribute(name) && !local.includes(name))
                el.removeAttribute(name);
        }
        for (const { name, value } of next.attributes) {
            if (el.getAttribute(name) !== value)
                el.setAttribute(name, value);
        }
        for (const [name, value] of bar)
            if (value)
                el.style.setProperty(name, value);
    }
    return { hold, fitCanvas };
})();
// Before the listeners for links, see trail.ts. What it is given is defined below.
const trail = startTrail({
    zoom: () => zoom.level(),
    dragged: () => dragged,
    origin: () => {
        const canvas = document.getElementById("canvas");
        return canvas ? originOf(canvas) : { x: 0, y: 0 };
    },
    visit: (memo, chapter) => visit(memo, chapter),
    restore: (view, memo, chapter) => restore(view, memo, chapter),
});
showDiagrams(document);
prepareKeep(document);
prepareFolds(document);
prepareCopyButtons(document);
prepareSorting(document);
prepareFileLinks(document);
// Forms with data-confirm ask before they are submitted.
document.addEventListener("submit", (e) => {
    const question = e.target instanceof HTMLElement ? e.target.dataset.confirm : undefined;
    if (question && !confirm(question))
        e.preventDefault();
});
// Forms with data-prompt ask for the value of their hidden field.
document.addEventListener("submit", (e) => {
    const form = e.target;
    if (!(form instanceof HTMLFormElement) || form.dataset.prompt === undefined)
        return;
    const field = form.querySelector("input[type=hidden]");
    const value = prompt(form.dataset.prompt, field.value);
    if (value === null)
        e.preventDefault();
    else
        field.value = value;
});
// Forms with data-stay are sent without loading the page again, which would
// lose the drafts. The server's change event then updates the page. The element
// that data-saved names, if any, shows that it worked until the form changes.
document.addEventListener("submit", async (e) => {
    const form = e.target;
    if (e.defaultPrevented || !(form instanceof HTMLFormElement) || !form.matches("[data-stay]"))
        return;
    e.preventDefault();
    let problem = "";
    try {
        // The answer is a redirect to this page, which need not be fetched.
        // The button that was pressed may carry a value (the effort menu).
        const body = new URLSearchParams(new FormData(form, e.submitter));
        const res = await fetch(form.action, { method: "POST", redirect: "manual", body });
        if (!res.ok && res.type !== "opaqueredirect")
            problem = (await res.text()).trim() || res.statusText;
    }
    catch {
        problem = "Could not reach the app.";
    }
    if (problem)
        alert(problem);
    const saved = document.getElementById(form.dataset.saved ?? "");
    if (saved)
        saved.hidden = problem !== "";
});
document.addEventListener("input", (e) => {
    const form = e.target instanceof Element ? e.target.closest("form[data-saved]") : null;
    const saved = document.getElementById(form?.dataset.saved ?? "");
    if (saved)
        saved.hidden = true;
});
// typing reports whether the event comes from an editor, its toolbar included,
// where keys are for the editor.
const typing = (e) => e.target instanceof Element && e.target.closest("[data-editor]") !== null;
// "Show all" shows the earlier inputs of a memo with many, until the page is
// left (memo.html). The attribute is on the memo, which updates do not replace.
document.addEventListener("click", (e) => {
    const button = e.target instanceof Element && e.target.closest("[data-inputs-toggle]");
    const memo = button && button.closest("[data-memo]");
    if (!memo)
        return;
    memo.toggleAttribute("data-all-inputs");
    // The button gave way to the other one, which takes over the focus.
    for (const other of button.parentElement.querySelectorAll("[data-inputs-toggle]")) {
        if (other !== button)
            other.focus({ preventScroll: true });
    }
});
// Zooming the canvas, with the buttons or with Ctrl and the wheel (which is
// also what a pinch on a touchpad sends). The level is kept in the browser,
// for each idea. It is set on the canvas's view, which updates do not replace.
const zoom = (() => {
    const steps = [0.25, 0.33, 0.5, 0.67, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 2];
    const min = 0.25;
    const max = 2;
    const key = `zoom:${location.pathname}`;
    const view = document.querySelector("main");
    let level = 1;
    function show() {
        view?.style.setProperty("--zoom", String(level));
        const label = document.getElementById("zoom-level");
        if (label)
            label.textContent = `${Math.round(level * 100)}%`;
    }
    // set changes the level and keeps the point of the canvas at (x, y) in the
    // window where it is, as far as the canvas can scroll.
    function set(to, x, y) {
        const canvas = view?.querySelector(".canvas");
        if (!view || !canvas)
            return;
        const before = canvas.getBoundingClientRect();
        const from = level;
        level = Math.min(max, Math.max(min, to));
        show();
        const after = canvas.getBoundingClientRect();
        view.scrollBy(after.left + ((x - before.left) / from) * level - x, after.top + ((y - before.top) / from) * level - y);
        try {
            localStorage.setItem(key, String(level));
        }
        catch {
            // Storage is off or full: the level lasts until the page is left.
        }
    }
    document.addEventListener("click", (e) => {
        const button = e.target instanceof Element ? e.target.closest("button") : null;
        if (!button || !view)
            return;
        let to;
        switch (button.id) {
            case "zoom-in":
                to = steps.find((s) => s > level + 0.005) ?? max;
                break;
            case "zoom-out":
                to = steps.findLast((s) => s < level - 0.005) ?? min;
                break;
            case "zoom-reset":
                to = 1;
                break;
            default:
                return;
        }
        const box = view.getBoundingClientRect();
        set(to, box.left + box.width / 2, box.top + box.height / 2);
    });
    view?.addEventListener("wheel", (e) => {
        if (!e.ctrlKey || !view.querySelector(".canvas"))
            return;
        if (e.target instanceof Element && e.target.closest("[data-maximised]"))
            return;
        e.preventDefault(); // the browser would zoom the whole page
        // A notch of a mouse wheel is far more than a step of a pinch.
        const delta = Math.min(20, Math.max(-20, e.deltaY));
        set(level * Math.exp(-delta / 100), e.clientX, e.clientY);
    }, { passive: false });
    document.addEventListener("live:refreshed", show);
    try {
        const stored = Number(localStorage.getItem(key));
        if (stored >= min && stored <= max)
            level = stored;
    }
    catch {
        // Storage is off.
    }
    show();
    return { level: () => level };
})();
// Panning: dragging an empty part of the canvas with the mouse scrolls it.
// Touch scrolls by itself.
(() => {
    const view = document.querySelector("main");
    if (!view)
        return;
    let last;
    view.addEventListener("pointerdown", (e) => {
        if (last || e.pointerType === "touch" || e.button !== 0)
            return;
        if (!(e.target instanceof Element && e.target.matches(".canvas")))
            return;
        last = { pointer: e.pointerId, x: e.clientX, y: e.clientY };
        view.setPointerCapture(e.pointerId);
        view.toggleAttribute("data-panning", true);
    });
    view.addEventListener("pointermove", (e) => {
        if (last?.pointer !== e.pointerId)
            return;
        view.scrollBy(last.x - e.clientX, last.y - e.clientY);
        last.x = e.clientX;
        last.y = e.clientY;
    });
    // Sent after the button is released and when the pointer is cancelled.
    view.addEventListener("lostpointercapture", (e) => {
        if (last?.pointer !== e.pointerId)
            return;
        last = undefined;
        view.toggleAttribute("data-panning", false);
    });
})();
// Pressing a memo anywhere, or moving the focus into it, brings it to the front
// of the others, which keep their order. The order is the memos' z-index; it
// lasts as long as the page and is set again after each refresh, which takes
// over the memos' style from the server.
(() => {
    const order = []; // IDs of the memos brought to the front, the frontmost last
    function apply() {
        const memos = order.map((id) => document.getElementById(id));
        order.splice(0, order.length, ...order.filter((_, i) => memos[i])); // forget archived memos
        memos.filter((memo) => memo !== null).forEach((memo, i) => (memo.style.zIndex = String(i + 1)));
    }
    function raise(target) {
        const memo = target instanceof Element ? target.closest("[data-memo]") : null;
        if (!memo || (order.at(-1) === memo.id && memo.style.zIndex))
            return;
        const i = order.indexOf(memo.id);
        if (i >= 0)
            order.splice(i, 1);
        order.push(memo.id);
        apply();
    }
    document.addEventListener("pointerdown", (e) => raise(e.target));
    document.addEventListener("memo:raise", (e) => raise(e.target));
    document.addEventListener("focusin", (e) => raise(e.target));
    document.addEventListener("live:refreshed", apply);
})();
// The memo focused last, which is the one pressed anywhere, that the focus moved
// into or that a chip showed, is marked with data-focused: it keeps its composer
// in view, which others only show while hovered or in use (input.css). Maximising a
// memo clears the mark, and a maximised memo, which always shows its composer,
// does not get it.
(() => {
    const canvas = document.getElementById("canvas");
    if (!canvas)
        return;
    const maximised = () => canvas.querySelector("[data-maximised]") !== null;
    let at = null; // where the focus went last: the ID, if it has one
    function mark(memo) {
        for (const other of canvas.querySelectorAll("[data-focused]")) {
            if (other !== memo)
                other.removeAttribute("data-focused");
        }
        memo?.toggleAttribute("data-focused", true);
    }
    function focus(target) {
        const memo = target instanceof Element ? target.closest("[data-memo]") : null;
        if (memo && !maximised())
            mark(memo);
    }
    document.addEventListener("pointerdown", (e) => {
        at = null;
        focus(e.target);
    });
    document.addEventListener("memo:raise", (e) => focus(e.target));
    document.addEventListener("focusin", (e) => {
        // The browser moves the focus to where it was when its window gets it
        // back, and so does a refresh: that focuses no memo anew.
        const to = (e.target instanceof Element && e.target.id) || e.target;
        if (to === at)
            return;
        at = to;
        focus(e.target);
    });
    // Several places maximise a memo.
    new MutationObserver(() => {
        if (maximised())
            mark(null);
    }).observe(canvas, { subtree: true, attributeFilter: ["data-maximised"] });
})();
// The memo that files are dragged over is marked with data-file-over, which shows
// its composer and that files can be dropped: the browser hovers nothing during
// such a drag.
(() => {
    function mark(memo) {
        for (const other of document.querySelectorAll("[data-file-over]")) {
            if (other !== memo)
                other.removeAttribute("data-file-over");
        }
        if (!memo || memo.hasAttribute("data-file-over"))
            return;
        memo.toggleAttribute("data-file-over", true);
        // The hint lies between the header and the composer, whose height varies.
        const hint = memo.querySelector(":scope > [data-drop-hint]");
        const head = memo.querySelector(":scope > header");
        const form = memo.querySelector(":scope > [data-composer]");
        if (!hint || !head || !form)
            return;
        hint.style.top = `${head.offsetTop + head.offsetHeight + 6}px`;
        hint.style.height = `${Math.max(0, form.offsetTop - head.offsetTop - head.offsetHeight - 12)}px`;
    }
    // Capturing, as an editor may stop the events.
    document.addEventListener("dragover", (e) => {
        const files = e.dataTransfer?.types.includes("Files");
        mark(files && e.target instanceof Element ? e.target.closest("[data-memo]") : null);
    }, true);
    document.addEventListener("dragleave", (e) => !e.relatedTarget && mark(null), true); // out of the window
    document.addEventListener("pointermove", () => mark(null)); // none come during a drag
    // A drop focuses the memo, so that its composer stays in view.
    document.addEventListener("drop", (e) => {
        mark(null);
        if (!(e.target instanceof Element))
            return;
        e.target.closest("[data-memo]")?.querySelector(":scope > [data-composer]")?.dispatchEvent(new Event("memo:raise", { bubbles: true }));
    }, true);
})();
// Measures how the composer of each memo lies over its text (input.css), into
// barProperties and data-fits, whenever one of the two or the card changes its
// size. A maximised memo keeps its measures for when it is shrunk, and one that is
// split for when it is not.
(() => {
    const canvas = document.getElementById("canvas");
    if (!canvas)
        return;
    function measure(memo) {
        const bar = memo.querySelector(":scope > [data-composer]");
        const body = memo.querySelector(":scope > [data-scroll]");
        const head = memo.querySelector(":scope > header");
        const last = body?.lastElementChild;
        if (!bar || !body || !head || !last || memo.matches("[data-maximised], [data-split]"))
            return;
        // Above a horizontal scrollbar. A long draft that would cover the header
        // reaches out of the card below instead.
        const scrollbar = body.offsetHeight - body.clientHeight;
        const bottom = Math.min(scrollbar, memo.clientHeight - head.offsetHeight - bar.offsetHeight);
        const values = [body.offsetWidth - body.clientWidth, bottom, Math.max(0, bar.offsetHeight + bottom - scrollbar)];
        barProperties.forEach((name, i) => memo.style.setProperty(name, `${values[i]}px`));
        // Whether the text needs no scrollbar by itself, or, if "wide", just a
        // horizontal one.
        const view = body.getBoundingClientRect();
        const scale = view.height / body.offsetHeight || 1; // the canvas may be zoomed
        const end = (last.getBoundingClientRect().bottom - view.top) / scale + body.scrollTop;
        if (end > body.clientHeight + 1)
            memo.removeAttribute("data-fits");
        else
            memo.setAttribute("data-fits", body.scrollWidth > body.clientWidth ? "wide" : "");
    }
    const sizes = new ResizeObserver((entries) => {
        const memos = new Set(entries.map(({ target }) => target.closest("[data-memo]")));
        for (const memo of memos)
            if (memo?.isConnected)
                measure(memo);
    });
    // An update replaces the text, so what is new is observed after each.
    const all = () => {
        for (const memo of canvas.querySelectorAll("[data-memo]")) {
            for (const el of [memo, ...memo.querySelectorAll(":scope > [data-composer], :scope > [data-scroll], :scope > [data-scroll] > *")]) {
                sizes.observe(el);
            }
            measure(memo);
        }
    };
    all();
    document.addEventListener("live:refreshed", all);
})();
// redrawLinks draws the links of memo, or of all memos, anew between the
// nearest edges of the cards as they are now. The server draws them the same
// way (connect in view.go), but does not know how high the cards are that
// were not resized: their content sets that.
function redrawLinks(canvas, memo) {
    const selector = memo ? `path[data-from="${CSS.escape(memo.id)}"], path[data-to="${CSS.escape(memo.id)}"]` : "path[data-from]";
    for (const path of canvas.querySelectorAll(selector)) {
        const from = document.getElementById(path.getAttribute("data-from") ?? "");
        const to = document.getElementById(path.getAttribute("data-to") ?? "");
        if (!from || !to)
            continue;
        const { d, ends } = connect(canvas, from, to);
        if (path.getAttribute("d") !== d)
            path.setAttribute("d", d);
        if (path.matches(".link"))
            path.setAttribute("data-ends", ends.join(" "));
    }
    markEnds(canvas);
}
// markEnds marks the connectors of the memos at which links end, for the dots
// there (input.css): data-ends is "agent" if all of them are links of agent
// memos, which are blue. data-lit marks those of a highlighted link.
function markEnds(canvas) {
    const ends = new Map();
    for (const path of canvas.querySelectorAll("path.link[data-ends]")) {
        const agent = path.hasAttribute("data-agent");
        const lit = path.hasAttribute("data-lit");
        const sides = (path.dataset.ends ?? "").split(" ");
        [path.dataset.from, path.dataset.to].forEach((id, i) => {
            const dot = document.getElementById(id ?? "")?.querySelector(`:scope > [data-connector="${sides[i]}"]`);
            if (!dot)
                return;
            const at = ends.get(dot);
            ends.set(dot, { agent: agent && (at?.agent ?? true), lit: lit || (at?.lit ?? false) });
        });
    }
    for (const dot of canvas.querySelectorAll("[data-connector]")) {
        const at = ends.get(dot);
        if (!at)
            dot.removeAttribute("data-ends");
        else if (dot.getAttribute("data-ends") !== (at.agent ? "agent" : ""))
            dot.setAttribute("data-ends", at.agent ? "agent" : "");
        dot.toggleAttribute("data-lit", at?.lit ?? false);
    }
}
// originOf returns where position 0 is on the canvas, from its top left corner:
// how far the canvas reaches left and up beyond it. Memos dragged there have a
// negative --x or --y.
function originOf(canvas) {
    const num = (name) => Number.parseFloat(canvas.style.getPropertyValue(name)) || 0;
    return { x: num("--canvas-left"), y: num("--canvas-top") };
}
// extentOf returns how far the canvas reaches right and down from position 0.
function extentOf(canvas) {
    const num = (name) => Number.parseFloat(canvas.style.getPropertyValue(name)) || 0;
    return { w: num("--canvas-w"), h: num("--canvas-h") };
}
// setCanvas gives the canvas the origin and the size.
function setCanvas(canvas, { x, y, w, h }) {
    canvas.style.setProperty("--canvas-left", `${x}px`);
    canvas.style.setProperty("--canvas-top", `${y}px`);
    canvas.style.setProperty("--canvas-w", `${w}px`);
    canvas.style.setProperty("--canvas-h", `${h}px`);
}
// boxOf returns the place of a memo card as it is drawn now.
function boxOf(canvas, m) {
    const num = (el, name) => Number.parseFloat(el.style.getPropertyValue(name));
    return {
        x: num(m, "--x"),
        y: num(m, "--y"),
        w: num(m, "--w"),
        // A maximised memo fills the view; it is drawn where it was.
        h: m.hasAttribute("data-maximised") ? num(m, "--h") || num(canvas, "--card-h") : m.offsetHeight,
    };
}
// connect returns the path of a link, like connect in view.go, and the edges
// of the cards from and to that it joins.
function connect(canvas, from, to) {
    const linkY = Number(canvas.dataset.linkY);
    let a = boxOf(canvas, from);
    let b = boxOf(canvas, to);
    const gapX = Math.max(b.x - (a.x + a.w), a.x - (b.x + b.w));
    const gapY = Math.max(b.y - (a.y + a.h), a.y - (b.y + b.h));
    const path = (x1, y1, c1x, c1y, c2x, c2y, x2, y2) => `M ${x1} ${y1} C ${c1x} ${c1y}, ${c2x} ${c2y}, ${x2} ${y2}`;
    if (gapX < 0 && gapY < 0) {
        const x1 = a.x + a.w;
        const x2 = b.x + b.w;
        const bow = Math.max(x1, x2) + 60;
        return { d: path(x1, a.y + linkY, bow, a.y + linkY, bow, b.y + linkY, x2, b.y + linkY), ends: ["right", "right"] };
    }
    if (gapY > gapX) {
        const ends = b.y < a.y ? ["top", "bottom"] : ["bottom", "top"];
        if (b.y < a.y)
            [a, b] = [b, a];
        const x1 = a.x + Math.trunc(a.w / 2);
        const y1 = a.y + a.h;
        const x2 = b.x + Math.trunc(b.w / 2);
        const c = Math.trunc((y1 + b.y) / 2);
        return { d: path(x1, y1, x1, c, x2, c, x2, b.y), ends };
    }
    const ends = b.x < a.x ? ["left", "right"] : ["right", "left"];
    if (b.x < a.x)
        [a, b] = [b, a];
    const x1 = a.x + a.w;
    const c = Math.trunc((x1 + b.x) / 2);
    return { d: path(x1, a.y + linkY, c, a.y + linkY, c, b.y + linkY, b.x, b.y + linkY), ends };
}
// Links follow the cards: when the page is drawn or refreshed and when a card
// changes its height, for example because its content grew.
(() => {
    const canvas = document.getElementById("canvas");
    if (!canvas)
        return;
    const heights = new ResizeObserver((entries) => {
        for (const { target } of entries) {
            if (target instanceof HTMLElement && target.isConnected)
                redrawLinks(canvas, target);
        }
    });
    const all = () => {
        for (const card of canvas.querySelectorAll("[data-memo], [data-memo-draft]"))
            heights.observe(card);
        redrawLinks(canvas);
    };
    all();
    document.addEventListener("live:refreshed", all);
    document.addEventListener("links:added", all); // newmemo.ts
})();
// Pointing at a memo highlights its links: data-lit is on them, on their light
// edges and, if there are any, on the canvas.
(() => {
    const canvas = document.getElementById("canvas");
    if (!canvas)
        return;
    let memo = ""; // the ID of the one pointed at
    function light() {
        let any = false;
        for (const path of canvas.querySelectorAll(".canvas-links path")) {
            const lit = memo !== "" && (path.dataset.from === memo || path.dataset.to === memo);
            path.toggleAttribute("data-lit", lit);
            any ||= lit;
        }
        canvas.toggleAttribute("data-lit", any);
        markEnds(canvas);
    }
    function point(at) {
        if (at === memo)
            return;
        memo = at;
        light();
    }
    canvas.addEventListener("pointerover", (e) => {
        if (e.pointerType === "touch" || !(e.target instanceof Element))
            return;
        point(e.target.closest("[data-memo]")?.id ?? "");
    });
    canvas.addEventListener("pointerleave", () => point(""));
    document.addEventListener("live:refreshed", light); // the links are new
})();
// edgeSpeed returns how far to scroll the view on this frame of a drag with
// the pointer at x, y in the window: the closer it is to an edge of the view,
// the faster, and not at all when it is further away than 48 pixels.
function edgeSpeed(view, x, y) {
    const edge = 48;
    const box = view.getBoundingClientRect();
    const near = (distance) => Math.max(0, edge - Math.max(0, distance));
    const speed = (p, lo, hi) => Math.trunc((near(hi - p) - near(p - lo)) / 3);
    return { dx: speed(x, box.left, box.right), dy: speed(y, box.top, box.bottom) };
}
// dragged reports whether the last press on the page became a drag of a card.
// The browser sends a click after one too.
let dragged = false;
// Dragging a memo by its header moves it, dragging the grip in
// a memo's corner resizes it. The server stores the result when the memo is dropped; if that
// fails or the drag is cancelled, the next refresh puts the memo back.
(() => {
    const start = 4; // pixels the pointer moves before a press becomes a drag
    let press;
    let drag;
    const prop = (el, name) => Number.parseFloat(el.style.getPropertyValue(name));
    // widthOf returns the width of a memo, heightOf the most it takes up.
    const widthOf = (memo) => prop(memo, "--w");
    const heightOf = (canvas, memo) => prop(memo, "--h") || prop(canvas, "--card-h"); // without --h, its content sets the height
    function begin(e, { id, resize, x, y }) {
        const memo = document.getElementById(id);
        const canvas = memo?.closest(".canvas");
        const view = memo?.closest("main");
        if (!live || !memo || !canvas || !view)
            return;
        const at = memo.getBoundingClientRect();
        memo.setPointerCapture(e.pointerId);
        dragged = true;
        memo.toggleAttribute(resize ? "data-resizing" : "data-dragging", true);
        drag = {
            pointer: e.pointerId,
            resize,
            memo,
            canvas,
            view,
            startX: x,
            startY: y,
            x: e.clientX,
            y: e.clientY,
            grabX: (x - (resize ? at.right : at.left)) / zoom.level(),
            grabY: (y - (resize ? at.bottom : at.top)) / zoom.level(),
            frame: requestAnimationFrame(scroll),
            release: live.hold(),
        };
    }
    // grow makes the canvas reach left and up beyond position 0 by x and y, if it
    // does not yet, and scrolls by as much, so that everything stays where it is
    // in the window. A canvas that could not scroll that far gets more room at the
    // right and the bottom until the drop.
    function grow({ canvas, view }, x, y) {
        const from = originOf(canvas);
        const to = { x: Math.max(from.x, x), y: Math.max(from.y, y) };
        if (to.x === from.x && to.y === from.y)
            return;
        const z = zoom.level();
        const left = view.scrollLeft + (to.x - from.x) * z;
        const top = view.scrollTop + (to.y - from.y) * z;
        const { w, h } = extentOf(canvas);
        setCanvas(canvas, {
            ...to,
            w: to.x === from.x ? w : Math.max(w, Math.ceil((left + view.clientWidth) / z) - to.x),
            h: to.y === from.y ? h : Math.max(h, Math.ceil((top + view.clientHeight) / z) - to.y),
        });
        view.scrollTo({ left, top, behavior: "instant" });
    }
    // move puts the memo, or its corner, under the pointer. Its place on the
    // canvas also changes when the canvas scrolls below a pointer at rest.
    function move(d) {
        const origin = d.canvas.getBoundingClientRect();
        const padding = Number(d.canvas.dataset.padding);
        const zero = originOf(d.canvas);
        const x = Math.round((d.x - origin.left) / zoom.level() - zero.x - d.grabX);
        const y = Math.round((d.y - origin.top) / zoom.level() - zero.y - d.grabY);
        if (d.resize) {
            const width = Math.max(Number(d.canvas.dataset.minW), x - prop(d.memo, "--x"));
            const height = Math.max(Number(d.canvas.dataset.minH), y - prop(d.memo, "--y"));
            d.memo.style.setProperty("--w", String(width));
            d.memo.style.setProperty("--h", String(height));
        }
        else {
            d.memo.style.setProperty("--x", String(x));
            d.memo.style.setProperty("--y", String(y));
            grow(d, Number(d.canvas.dataset.paddingLeft) - x, padding - y);
        }
        // Make room; the server sets the final size.
        const right = prop(d.memo, "--x") + widthOf(d.memo);
        const bottom = prop(d.memo, "--y") + heightOf(d.canvas, d.memo);
        const w = Math.max(prop(d.canvas, "--canvas-w"), right + 2 * padding);
        const h = Math.max(prop(d.canvas, "--canvas-h"), bottom + 2 * padding);
        d.canvas.style.setProperty("--canvas-w", `${w}px`);
        d.canvas.style.setProperty("--canvas-h", `${h}px`);
        redrawLinks(d.canvas, d.memo);
    }
    // scroll runs on every frame of a drag and scrolls while the pointer is
    // near an edge of the view, the faster the closer it is.
    function scroll() {
        if (!drag)
            return;
        let { dx, dy } = edgeSpeed(drag.view, drag.x, drag.y);
        if (drag.resize) {
            // A grip is often near an edge to begin with. The memo must not grow
            // or shrink on its own until the pointer goes towards that edge.
            if (dx * (drag.x - drag.startX) <= 0)
                dx = 0;
            if (dy * (drag.y - drag.startY) <= 0)
                dy = 0;
        }
        if (dx || dy) {
            drag.view.scrollBy(dx, dy);
            move(drag);
        }
        drag.frame = requestAnimationFrame(scroll);
    }
    async function end(drop) {
        press = undefined;
        const d = drag;
        if (!d)
            return;
        drag = undefined;
        cancelAnimationFrame(d.frame);
        d.memo.toggleAttribute(d.resize ? "data-resizing" : "data-dragging", false);
        const { move, resize } = d.memo.dataset;
        const value = (name) => String(prop(d.memo, name));
        try {
            if (drop) {
                await fetch((d.resize ? resize : move) ?? "", {
                    method: "POST",
                    body: new URLSearchParams(d.resize ? { w: value("--w"), h: value("--h") } : { x: value("--x"), y: value("--y") }),
                    keepalive: true, // also when the user leaves the page right away
                });
            }
        }
        catch {
            // The server is gone; the page shows its state again once it is back.
        }
        finally {
            d.release();
        }
    }
    document.addEventListener("pointerdown", (e) => {
        if (!drag)
            dragged = false;
        if (drag || !e.isPrimary || e.button !== 0 || !(e.target instanceof Element))
            return;
        const handle = e.target.closest("[data-drag], [data-grip]");
        const memo = handle?.closest("[data-move]:not([data-maximised])");
        press =
            handle && memo
                ? { pointer: e.pointerId, id: memo.id, resize: handle.matches("[data-grip]"), x: e.clientX, y: e.clientY }
                : undefined;
    });
    document.addEventListener("pointermove", (e) => {
        if (press?.pointer === e.pointerId && Math.hypot(e.clientX - press.x, e.clientY - press.y) >= start) {
            begin(e, press);
            press = undefined;
        }
        if (drag?.pointer !== e.pointerId)
            return;
        drag.x = e.clientX;
        drag.y = e.clientY;
        move(drag);
    });
    document.addEventListener("pointerup", (e) => {
        if (e.pointerId === (drag ?? press)?.pointer)
            void end(true);
    });
    document.addEventListener("pointercancel", (e) => {
        if (e.pointerId === (drag ?? press)?.pointer)
            void end(false);
    });
    document.addEventListener("keydown", (e) => {
        if (e.key === "Escape")
            void end(false);
    });
    // The wheel scrolls during a drag too. Scroll events do not bubble.
    document.addEventListener("scroll", () => drag && move(drag), true);
})();
// The toast at the bottom of the canvas says what was just done and offers to
// undo it. There is one, so what is said last replaces what was there. Live
// updates leave it alone.
const toast = (() => {
    const el = document.createElement("div");
    el.id = "toast";
    el.setAttribute("role", "status");
    el.hidden = true;
    el.className =
        "absolute bottom-5 left-1/2 z-30 flex -translate-x-1/2 items-center gap-4 rounded-lg bg-stone-800 px-4 py-2.5 text-sm text-surface shadow-lg";
    el.innerHTML = `<div><p data-text></p><p data-note class="text-xs text-stone-400"></p></div>
    <button type="button" data-undo class="cursor-pointer rounded-md px-2 py-1 font-semibold text-emerald-300 hover:bg-stone-700 focus-visible:outline-2 focus-visible:outline-emerald-500">Undo</button>`;
    document.querySelector("main")?.parentElement?.append(el);
    const text = el.querySelector("[data-text]");
    const note = el.querySelector("[data-note]");
    const button = el.querySelector("[data-undo]");
    let shown;
    let hiding;
    function hide() {
        shown = undefined;
        el.hidden = true;
    }
    // wait hides the toast after the seconds its message has, counted from now.
    function wait() {
        clearTimeout(hiding);
        if (shown)
            hiding = window.setTimeout(hide, shown.seconds * 1000);
    }
    function say(message) {
        shown = message;
        text.textContent = message.text;
        note.textContent = message.note ?? "";
        note.hidden = !message.note;
        button.hidden = !message.undo;
        button.disabled = false;
        el.hidden = false;
        wait();
    }
    button.addEventListener("click", async () => {
        const message = shown;
        if (!message?.undo)
            return;
        clearTimeout(hiding);
        button.disabled = true;
        const undone = await message.undo();
        if (shown !== message)
            return; // something else was said meanwhile
        button.disabled = false;
        if (undone)
            hide();
        else
            wait();
    });
    return { say, wait, shows: (message) => message !== undefined && shown === message };
})();
// popUp makes a menu that is a popover stand above the element with the ID
// anchor, which holds the button that opens it. The browser opens and closes it.
// The arrow keys move through its items, and it goes with the anchor when an
// update takes that away.
function popUp(menu, anchor) {
    const isOpen = () => menu.matches(":popover-open");
    const itemsOf = () => [...menu.querySelectorAll("[role=menuitem]:enabled")];
    function place() {
        if (!isOpen())
            return;
        const at = document.getElementById(anchor)?.getBoundingClientRect();
        if (!at) {
            menu.hidePopover();
            return;
        }
        menu.style.left = `${Math.max(8, at.right - menu.offsetWidth)}px`;
        menu.style.top = `${Math.max(8, at.top - menu.offsetHeight - 6)}px`;
    }
    // toggle comes after the menu is shown, but before it is painted.
    menu.addEventListener("toggle", () => {
        place();
        if (isOpen() && !menu.contains(document.activeElement))
            itemsOf()[0]?.focus();
    });
    document.addEventListener("live:refreshed", place);
    window.addEventListener("resize", () => isOpen() && menu.hidePopover());
    window.addEventListener("keydown", (e) => {
        if (!isOpen() || e.isComposing)
            return;
        if (e.key === "Escape") {
            menu.hidePopover();
        }
        else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
            const items = itemsOf();
            const at = items.indexOf(document.activeElement); // -1 if none is chosen yet
            items[e.key === "ArrowDown" ? (at + 1) % items.length : (Math.max(at, 0) + items.length - 1) % items.length]?.focus();
        }
        else {
            return;
        }
        e.preventDefault();
        e.stopPropagation();
    }, { capture: true });
}
// The list of what a prune button removes (prune-lists in bar.html) stands beside
// it, as far down as the window has room. input.css shows it.
(() => {
    const agents = document.getElementById("agents");
    if (!agents)
        return;
    function place() {
        const top = agents.parentElement.getBoundingClientRect().top; // of the bar, which is below the banner
        const bottom = Math.min(agents.getBoundingClientRect().bottom, window.innerHeight - 8);
        for (const list of agents.querySelectorAll("[data-prune-list]")) {
            list.style.top = `${Math.max(8, bottom - list.offsetHeight) - top}px`;
        }
    }
    const toButtons = (e) => {
        if (e.target instanceof Element && e.target.closest("#agent-tools"))
            place();
    };
    agents.addEventListener("pointerover", toButtons);
    agents.addEventListener("focusin", toButtons);
    document.addEventListener("live:refreshed", place);
    window.addEventListener("resize", place);
})();
// "Reset layout" (data-reset-layout) arranges the memos at once; the toast
// offers to go back to how they lay before, which the server answers with. The
// update that follows moves the cards.
//
// There are two ways to do so: with data-reset-layout="keep" the memos keep
// their sizes. The menu next to the button (#reset-menu) offers both, and the
// button does what was chosen last, in this browser and for all ideas.
(() => {
    const menu = document.getElementById("reset-menu");
    if (!menu)
        return;
    const key = "reset-layout";
    // The buttons are in a part that updates replace, so what they show goes by
    // an element around it.
    const around = document.getElementById("canvas-tools")?.parentElement;
    const showChosen = (keep) => around?.toggleAttribute("data-keep-sizes", keep);
    try {
        showChosen(localStorage.getItem(key) === "keep");
    }
    catch {
        // Storage is off.
    }
    window.addEventListener("storage", (e) => {
        if (e.key === key)
            showChosen(e.newValue === "keep"); // chosen in another tab
    });
    function choose(keep) {
        showChosen(keep);
        try {
            if (keep)
                localStorage.setItem(key, "keep");
            else
                localStorage.removeItem(key);
        }
        catch {
            // Storage is off or full: the choice lasts until the page is left.
        }
    }
    popUp(menu, "reset-tools");
    // heightsOf returns how high the cards are, by memo ID, so that the server
    // leaves no more room between them than it takes. It is their height without
    // the sizes the user gave them: those are dropped, or the server knows them.
    function heightsOf(canvas) {
        const heights = {};
        for (const memo of canvas.querySelectorAll("[data-memo]:not([data-agent-memo])")) {
            // A copy, so that the memo keeps its size should the request fail.
            const card = memo.cloneNode(true);
            card.style.removeProperty("--h");
            card.style.setProperty("--w", canvas.dataset.cardW ?? "");
            card.style.visibility = "hidden";
            // A card of the default width has one column.
            for (const name of ["data-maximised", "data-split", "data-cols", "data-cols-flow", "data-wide"])
                card.removeAttribute(name);
            canvas.append(card);
            heights[memo.id] = card.offsetHeight;
            card.remove();
        }
        return heights;
    }
    // widthOf returns how much of the canvas the window shows side by side, so
    // that the server puts nothing further right.
    function widthOf(view) {
        view.style.overflowY = "scroll"; // the canvas may need the scrollbar afterwards
        const width = Math.floor(view.clientWidth / zoom.level());
        view.style.overflowY = "";
        return width;
    }
    // post sends fields to url and returns the answer. If that fails, it says so
    // and returns undefined.
    async function post(url, fields, failed) {
        try {
            const res = await fetch(url, { method: "POST", body: new URLSearchParams(fields) });
            if (res.ok)
                return res;
            alert(`${failed}: ${(await res.text()).trim()}`);
        }
        catch {
            alert(`${failed}: the server cannot be reached.`);
        }
        return undefined;
    }
    // scrollAfterUpdate scrolls the canvas once the page shows the new layout:
    // before, it may not be large enough. to returns where to, once the canvas has
    // its new size.
    function scrollAfterUpdate(view, to) {
        live?.fitCanvas();
        document.addEventListener("live:refreshed", () => view.scrollTo({ ...to(), behavior: "instant" }), { once: true });
        document.dispatchEvent(new Event("live:refresh"));
    }
    let busy = false;
    let said; // of the last reset that changed something
    async function reset(keep) {
        const canvas = document.getElementById("canvas");
        const view = canvas?.parentElement;
        const { resetUrl, setUrl } = menu.dataset;
        if (!canvas || !view || !resetUrl || !setUrl)
            return;
        const { scrollLeft, scrollTop } = view;
        const zero = originOf(canvas);
        const from = { x: scrollLeft - zero.x * zoom.level(), y: scrollTop - zero.y * zoom.level() };
        const fields = { heights: JSON.stringify(heightsOf(canvas)), width: String(widthOf(view)) };
        if (keep)
            fields["keep-sizes"] = "1";
        const res = await post(resetUrl, fields, "The layout could not be reset");
        if (!res)
            return;
        if (res.status === 204) {
            // Nothing moved. After a second click, the first can still be undone.
            if (toast.shows(said))
                toast.wait();
            else
                toast.say({ text: "The memos are already arranged", seconds: 4 });
            return;
        }
        const before = await res.text();
        // The first memos, such as the bookmarked ones, are at the top left. With
        // their sizes kept, the memos often move only a little, so the canvas stays
        // scrolled down as far as it was.
        scrollAfterUpdate(view, () => ({ left: 0, top: keep ? scrollTop : 0 }));
        said = {
            text: "Layout reset",
            seconds: 15, // time to look around
            undo: async () => {
                if (!(await post(setUrl, { layout: before }, "The reset could not be undone")))
                    return false;
                scrollAfterUpdate(view, () => {
                    const zero = originOf(canvas); // from counts from position 0 of the canvas
                    return { left: from.x + zero.x * zoom.level(), top: from.y + zero.y * zoom.level() };
                });
                return true;
            },
        };
        toast.say(said);
    }
    document.addEventListener("click", (e) => {
        const button = e.target instanceof Element ? e.target.closest("[data-reset-layout]") : null;
        if (!button)
            return;
        const keep = button.dataset.resetLayout === "keep";
        if (menu.contains(button)) {
            menu.hidePopover();
            choose(keep);
        }
        if (busy)
            return;
        busy = true;
        void reset(keep).finally(() => (busy = false));
    });
})();
// Linking and unlinking memos. The server stores the change and tells the
// control agent with its next prompt; the update that follows draws the link
// and the chips, or takes them away. A toast offers to undo the change.
const links = (() => {
    const titleOf = (memo) => memo.querySelector("h2")?.textContent?.trim() ?? memo.id;
    // post links (linked) or unlinks memos a and b, and says so in a toast with
    // an Undo button, unless it is the undo itself. It reports whether it worked.
    async function post(a, b, linked, undo = false) {
        const what = linked ? "linked" : "unlinked";
        try {
            const res = await fetch((linked ? a.dataset.linkUrl : a.dataset.unlinkUrl) ?? "", {
                method: "POST",
                body: new URLSearchParams({ to: b.id }),
            });
            if (!res.ok) {
                alert(`The memos could not be ${what}: ${(await res.text()).trim()}`);
                return false;
            }
        }
        catch {
            alert(`The memos could not be ${what}: the server cannot be reached.`);
            return false;
        }
        if (undo)
            return true;
        if (linked) {
            // The memo it went to flashes, like one shown from the updates sidebar.
            b.toggleAttribute("data-flash", true);
            window.setTimeout(() => b.removeAttribute("data-flash"), 1600);
        }
        toast.say({
            text: `${linked ? "Linked" : "Unlinked"} “${titleOf(a)}” and “${titleOf(b)}”`,
            note: a.matches("[data-user-memo]") || b.matches("[data-user-memo]") ? "Agents don't hear of it." : "The control agent hears of it with its next message.",
            seconds: 8,
            undo: () => post(a, b, !linked, true),
        });
        return true;
    }
    // linked returns the memos linked to memo, as the canvas draws them.
    function linked(canvas, memo) {
        const ids = new Set();
        for (const path of canvas.querySelectorAll("path.link")) {
            const from = path.dataset.from;
            const to = path.dataset.to;
            if (from === memo.id && to)
                ids.add(to);
            if (to === memo.id && from)
                ids.add(from);
        }
        return ids;
    }
    // mark marks the link between memos a and b on the canvas, or no link.
    function mark(a, b) {
        for (const path of document.querySelectorAll("path.link[data-hot]"))
            path.removeAttribute("data-hot");
        if (!a || !b)
            return;
        for (const path of document.querySelectorAll("path.link")) {
            const { from, to } = path.dataset;
            if ((from === a && to === b) || (from === b && to === a))
                path.toggleAttribute("data-hot", true);
        }
    }
    return { post, linked, mark, titleOf };
})();
// Dragging a connector dot of a memo onto another memo links the two. The
// memo under the pointer counts, wherever on it the pointer is; the link then
// snaps to it and is drawn as it will be. Memos already linked, and the memo
// itself, are refused. Dropping on the background offers to add a linked memo
// there (canvasmenu.ts). Escape, or dropping elsewhere, cancels.
(() => {
    const canvas = document.getElementById("canvas");
    const view = canvas?.closest("main");
    if (!canvas || !view)
        return;
    const start = 4; // pixels the pointer moves before a press becomes a drag
    const ns = "http://www.w3.org/2000/svg";
    const preview = document.createElementNS(ns, "svg");
    preview.classList.add("link-preview");
    const line = document.createElementNS(ns, "path");
    preview.append(line);
    const label = document.createElement("div");
    label.className =
        "pointer-events-none absolute z-[100002] rounded-full px-2.5 py-0.5 text-xs font-medium whitespace-nowrap text-white shadow-md";
    let drag;
    // pathTo returns the path of a link from the box a to the point x, y, from
    // the edge of a nearest to it, like connect does between two cards.
    function pathTo(a, x, y) {
        const linkY = Number(canvas.dataset.linkY);
        const gapX = Math.max(x - (a.x + a.w), a.x - x);
        const gapY = Math.max(y - (a.y + a.h), a.y - y);
        if (gapY > gapX) {
            const x1 = a.x + Math.trunc(a.w / 2);
            const y1 = y > a.y ? a.y + a.h : a.y;
            const c = (y1 + y) / 2;
            return `M ${x1} ${y1} C ${x1} ${c}, ${x} ${c}, ${x} ${y}`;
        }
        const x1 = x > a.x ? a.x + a.w : a.x;
        const y1 = a.y + linkY;
        const c = (x1 + x) / 2;
        return `M ${x1} ${y1} C ${c} ${y1}, ${c} ${y}, ${x} ${y}`;
    }
    function begin(d) {
        d.started = true;
        dragged = true;
        d.release = live?.hold();
        d.refused = links.linked(canvas, d.source);
        d.refused.add(d.source.id);
        canvas.toggleAttribute("data-linking", true);
        d.source.toggleAttribute("data-link-source", true);
        for (const id of d.refused)
            document.getElementById(id)?.toggleAttribute("data-link-refused", true);
        d.dot.toggleAttribute("data-hot", true);
        preview.setAttribute("width", String(canvas.offsetWidth));
        preview.setAttribute("height", String(canvas.offsetHeight));
        canvas.append(preview, label);
        d.frame = requestAnimationFrame(scroll);
    }
    // move follows the pointer: it finds the memo under it, if any, and draws
    // the link to it or to the pointer.
    function move(d) {
        const under = document.elementFromPoint(d.x, d.y)?.closest(".canvas [data-memo]") ?? undefined;
        const refused = under !== undefined && d.refused.has(under.id);
        const target = under && !refused ? under : undefined;
        if (target !== d.target) {
            d.target?.toggleAttribute("data-link-target", false);
            target?.toggleAttribute("data-link-target", true);
            d.target = target;
        }
        const origin = canvas.getBoundingClientRect();
        const zero = originOf(canvas);
        const x = (d.x - origin.left) / zoom.level() - zero.x;
        const y = (d.y - origin.top) / zoom.level() - zero.y;
        line.setAttribute("d", target ? connect(canvas, d.source, target).d : pathTo(boxOf(canvas, d.source), x, y));
        preview.toggleAttribute("data-refused", refused);
        label.hidden = !under || under === d.source;
        label.textContent = refused ? "Already linked" : `Link to “${links.titleOf(under ?? d.source)}”`;
        label.classList.toggle("bg-emerald-600", !refused);
        label.classList.toggle("bg-stone-600", refused);
        label.classList.toggle("dark:bg-stone-300", refused);
        label.style.left = `${x + 16 + zero.x}px`;
        label.style.top = `${y + 16 + zero.y}px`;
    }
    function scroll() {
        if (!drag?.started)
            return;
        const { dx, dy } = edgeSpeed(view, drag.x, drag.y);
        if (dx || dy) {
            view.scrollBy(dx, dy);
            move(drag);
        }
        drag.frame = requestAnimationFrame(scroll);
    }
    function end(drop) {
        const d = drag;
        if (!d)
            return;
        drag = undefined;
        if (!d.started)
            return;
        cancelAnimationFrame(d.frame);
        const offer = drop && !d.target && onBackground(document.elementFromPoint(d.x, d.y));
        if (!offer)
            preview.remove();
        label.remove();
        canvas.toggleAttribute("data-linking", false);
        d.dot.toggleAttribute("data-hot", false);
        for (const el of document.querySelectorAll("[data-link-source], [data-link-target], [data-link-refused]")) {
            el.removeAttribute("data-link-source");
            el.removeAttribute("data-link-target");
            el.removeAttribute("data-link-refused");
        }
        d.release?.();
        if (drop && d.target)
            void links.post(d.source, d.target, true);
        // The link stays until the menu closes. The release of the button closes what
        // is open, so the menu waits for that.
        if (offer)
            setTimeout(() => offerLinked(d.source, links.titleOf(d.source), { x: d.x, y: d.y }, () => preview.remove()));
    }
    canvas.addEventListener("pointerdown", (e) => {
        if (drag || !e.isPrimary || e.button !== 0 || !(e.target instanceof HTMLElement))
            return;
        const dot = e.target.closest("[data-connector]");
        const source = dot?.closest("[data-memo]");
        if (!dot || !source)
            return;
        e.preventDefault(); // no text selection
        document.getElementById("canvas-menu")?.hidePopover(); // from the link before
        dot.setPointerCapture(e.pointerId);
        drag = {
            pointer: e.pointerId,
            source,
            dot,
            refused: new Set(),
            startX: e.clientX,
            startY: e.clientY,
            x: e.clientX,
            y: e.clientY,
            started: false,
            frame: 0,
        };
    });
    document.addEventListener("pointermove", (e) => {
        if (drag?.pointer !== e.pointerId)
            return;
        drag.x = e.clientX;
        drag.y = e.clientY;
        if (!drag.started) {
            if (Math.hypot(drag.x - drag.startX, drag.y - drag.startY) < start)
                return;
            begin(drag);
        }
        move(drag);
    });
    document.addEventListener("pointerup", (e) => {
        if (drag?.pointer === e.pointerId)
            end(true);
    });
    document.addEventListener("pointercancel", (e) => {
        if (drag?.pointer === e.pointerId)
            end(false);
    });
    document.addEventListener("keydown", (e) => {
        if (e.key === "Escape" && drag) {
            e.stopPropagation();
            end(false);
        }
    });
    document.addEventListener("scroll", () => drag?.started && move(drag), true);
})();
// Unlinking: with the × on a link chip in a memo, or with the × that shows in
// the middle of a link on the canvas while it is hovered. Either marks the
// link while it is hovered.
(() => {
    const canvas = document.getElementById("canvas");
    if (!canvas)
        return;
    // The × on the canvas, for the hovered link. Live updates leave it alone.
    const button = document.createElement("button");
    button.type = "button";
    button.hidden = true;
    button.title = "Unlink";
    button.className =
        "absolute z-[100001] flex size-6 -translate-x-1/2 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full border-[1.5px] border-rose-600 bg-surface text-rose-600 dark:text-rose-400 shadow-md hover:bg-rose-600 hover:text-white focus-visible:outline-2 focus-visible:outline-emerald-500";
    button.innerHTML = `<span class="sr-only">Unlink</span><svg viewBox="0 0 16 16" class="size-3 fill-none stroke-current stroke-2" stroke-linecap="round" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8"/></svg>`;
    canvas.append(button);
    let link;
    let hiding;
    function show(path) {
        const { from, to } = path.dataset;
        if (!from || !to)
            return;
        clearTimeout(hiding);
        link = { from, to };
        const mid = path.getPointAtLength(path.getTotalLength() / 2);
        const zero = originOf(canvas);
        button.style.left = `${mid.x + zero.x}px`;
        button.style.top = `${mid.y + zero.y}px`;
        const a = document.getElementById(from);
        const b = document.getElementById(to);
        button.title = a && b ? `Unlink “${links.titleOf(a)}” and “${links.titleOf(b)}”` : "Unlink";
        button.hidden = false;
        links.mark(from, to);
    }
    // hide hides the × soon, unless the pointer goes on to it or back to the link.
    function hide() {
        clearTimeout(hiding);
        hiding = window.setTimeout(() => {
            button.hidden = true;
            link = undefined;
            links.mark();
        }, 300);
    }
    canvas.addEventListener("pointerover", (e) => {
        if (e.pointerType === "touch")
            return;
        const path = e.target instanceof SVGPathElement && e.target.matches("[data-hit]") ? e.target : undefined;
        if (path)
            show(path);
        else if (e.target === button || button.contains(e.target))
            clearTimeout(hiding);
    });
    canvas.addEventListener("pointerout", (e) => {
        const from = e.target;
        if ((from instanceof SVGPathElement && from.matches("[data-hit]")) || from === button || button.contains(from))
            hide();
    });
    button.addEventListener("click", () => {
        const a = link && document.getElementById(link.from);
        const b = link && document.getElementById(link.to);
        button.hidden = true;
        link = undefined;
        links.mark();
        if (a && b)
            void links.post(a, b, false);
    });
    // A refresh may have moved or removed the link.
    document.addEventListener("live:refreshed", () => {
        if (!link)
            return;
        button.hidden = true;
        link = undefined;
        links.mark();
    });
    // The chips: hovering the × marks the link, clicking it unlinks.
    document.addEventListener("pointerover", (e) => {
        const x = e.target instanceof Element ? e.target.closest("[data-unlink-to]") : null;
        const memo = x?.closest("[data-memo]");
        if (x && memo)
            links.mark(memo.id, x.dataset.unlinkTo);
    });
    document.addEventListener("pointerout", (e) => {
        if (e.target instanceof Element && e.target.closest("[data-unlink-to]") && !link)
            links.mark();
    });
    document.addEventListener("click", (e) => {
        const x = e.target instanceof Element ? e.target.closest("[data-unlink-to]") : null;
        const a = x?.closest("[data-memo]");
        const b = document.getElementById(x?.dataset.unlinkTo ?? "");
        if (!x || !a || !b)
            return;
        links.mark();
        void links.post(a, b, false);
    });
})();
// A click anywhere on an unread memo marks it as seen, at the version the page
// shows. Dragging it does not.
document.addEventListener("click", (e) => {
    const memo = e.target instanceof Element ? e.target.closest("[data-unread]") : null;
    if (!memo || (dragged && e.detail > 0))
        return; // detail is 0 for a click with a key
    const version = memo.dataset.unread ?? "";
    // Leave the memo exactly as the server will send it. Otherwise the next
    // refresh would replace it and undo what the click did, such as selecting
    // a word.
    memo.removeAttribute("data-unread");
    const mark = memo.querySelector("[data-unread-mark]");
    const header = mark?.parentElement;
    mark?.remove();
    header?.normalize();
    // If this fails, the next refresh shows the mark again.
    fetch(memo.dataset.see ?? "", {
        method: "POST",
        body: new URLSearchParams({ version }),
        keepalive: true, // the click may have been on a link
    }).catch(() => { });
});
// Archiving a memo with the button in its header, once the user confirms it,
// since it cannot be undone. The update that follows removes the card.
document.addEventListener("click", async (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-archive]") : null;
    if (!button || !confirm("Archive this memo? It leaves the canvas and can't be changed until it is restored with its link on a linked memo."))
        return;
    try {
        const res = await fetch(button.dataset.archive ?? "", { method: "POST" });
        if (!res.ok)
            alert(`The memo could not be archived: ${(await res.text()).trim()}`);
    }
    catch {
        alert("The memo could not be archived: the server cannot be reached.");
    }
});
// Deleting an attached file with the button in the list at the bottom of a
// memo. The update that follows takes the file off the page.
document.addEventListener("click", async (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-delete-file]") : null;
    if (!button)
        return;
    const name = button.dataset.name ?? "";
    if (!confirm(`Delete “${name}” for good? Links to it, also in other memos, become plain text. The control agent is told on its next turn${button.closest("[data-user-memo]") ? ", unless only notes to self link to it" : ""}.`))
        return;
    try {
        const res = await fetch(button.dataset.deleteFile ?? "", { method: "POST" });
        if (!res.ok)
            alert(`“${name}” could not be deleted: ${(await res.text()).trim()}`);
    }
    catch {
        alert(`“${name}” could not be deleted: the server cannot be reached.`);
    }
});
// Setting or removing one of the user's marks with its button in a memo's
// header: the bookmark, or "have a look". The update that follows shows it. A
// bookmarked memo moves only with "Reset layout".
document.addEventListener("click", async (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-bookmark], [data-look-url]") : null;
    if (!button)
        return;
    const bookmark = button.dataset.bookmark;
    const name = bookmark === undefined ? "mark “have a look”" : "bookmark";
    const on = button.getAttribute("aria-pressed") !== "true";
    try {
        const res = await fetch(bookmark ?? button.dataset.lookUrl ?? "", { method: "POST", body: new URLSearchParams({ on: String(on) }) });
        if (!res.ok)
            alert(`The ${name} could not be changed: ${(await res.text()).trim()}`);
    }
    catch {
        alert(`The ${name} could not be changed: the server cannot be reached.`);
    }
});
// Unarchiving a memo with its link chip on a memo that links to it, or with
// its button in the archive sidebar. The update that follows draws the memo
// where the server placed it; then the canvas shows it (see showMemo).
document.addEventListener("click", async (e) => {
    const chip = e.target instanceof Element ? e.target.closest("[data-unarchive]") : null;
    if (!chip)
        return;
    const id = chip.dataset.restore ?? "";
    try {
        const res = await fetch(chip.dataset.unarchive ?? "", { method: "POST" });
        if (!res.ok) {
            alert(`The memo could not be restored: ${(await res.text()).trim()}`);
            return;
        }
    }
    catch {
        alert("The memo could not be restored: the server cannot be reached.");
        return;
    }
    // The update may come before or after the answer: wait a few seconds for it.
    for (let i = 0; i < 50; i++) {
        const memo = document.getElementById(id);
        if (memo?.matches("[data-move]")) {
            trail.end();
            const open = document.querySelector("[data-maximised]");
            if (open)
                shrinkMemo(open);
            showMemo(memo);
            return;
        }
        await new Promise((resolve) => setTimeout(resolve, 100));
    }
});
// shrinkMemo ends that. A card that is not wide enough for the two areas of a split
// memo gets its usual form at once, as the canvas may be scrolled to it next.
function shrinkMemo(memo) {
    memo.toggleAttribute("data-maximised", false);
    syncSplit(memo);
}
// maximiseMemo also closes what lies over a part of the canvas, as the memo then
// fills it.
function maximiseMemo(memo) {
    closeSettings();
    closeSidebar();
    memo.toggleAttribute("data-maximised", true);
    syncSplit(memo); // at once, as a chapter may be gone to next
}
// Maximising a memo with the button in its header, until the button or Escape
// shrinks it again, Escape also while writing in the memo's composer. The state
// is the memo's data-maximised; input.css does the rest.
(() => {
    const maximised = () => document.querySelector("[data-maximised]");
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const memo = e.target.closest("[data-maximise]")?.closest("[data-move]");
        if (memo) {
            if (memo.hasAttribute("data-maximised"))
                shrinkMemo(memo);
            else
                maximiseMemo(memo);
            return;
        }
        // A link to another memo, which is behind this one: maximise that one instead, and
        // have the canvas show it once it is shrunk.
        const open = maximised();
        const link = e.target.closest('a[href^="#"]:not([data-jump])');
        if (!open || !link || typing(e) || e.ctrlKey || e.metaKey || e.shiftKey)
            return;
        const next = document.getElementById(link.hash.slice(1));
        if (!next?.matches("[data-move]") || next === open)
            return;
        shrinkMemo(open);
        next.scrollIntoView();
        maximiseMemo(next);
    });
    document.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing)
            return;
        // In an editor only its text counts: Escape in the field for a link's
        // address goes back to the text (see composer.ts).
        const text = e.target instanceof Element ? e.target.closest(".ql-editor") : null;
        if (typing(e) && !text)
            return;
        // Escape closes an open transcript first. Its listener runs after this one.
        if (document.getElementById("session-tip")?.hidden === false)
            return;
        const memo = maximised();
        if (!memo)
            return;
        shrinkMemo(memo);
        // What is written stays; the editor gives up the focus so that the next
        // keys don't go on into a memo no longer in front.
        text?.blur();
    });
})();
// Enlarging an image of a memo: a click on it shows it as large as the card
// allows, over the card below its header, which keeps showing the title
// (data-zoom in memo.html), until the x, a click
// on the enlarged image or around it, or Escape closes it again. Escape
// closes it before it shrinks a maximised memo. Images in the composer and
// in links are left alone. A diagram fills the space it gets (data-fill).
//
// A table is enlarged in the same way, with a button at its top right corner that
// shows while the table is hovered. It scrolls if it is larger than the card, and
// can be selected: a click on it does not close it.
(() => {
    const close = (zoom) => {
        zoom.hidden = true;
        zoom.querySelector("[data-zoom-img]")?.removeAttribute("src");
        zoom.querySelector("[data-zoom-table]")?.replaceChildren();
    };
    // open shows the memo's data-zoom, with either the image or the table in it.
    function open(memo, zoom, table) {
        const head = memo.querySelector(":scope > [data-drag]");
        zoom.style.top = `${head ? head.offsetTop + head.offsetHeight : 0}px`;
        zoom.querySelector("[data-zoom-img]").hidden = table;
        zoom.querySelector("[data-zoom-table]").hidden = !table;
        zoom.hidden = false;
        zoom.focus({ preventScroll: true }); // for Escape, without a ring on the x
    }
    const zoomOf = (memo) => memo?.querySelector(":scope > [data-zoom]") ?? null;
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const shown = e.target.closest("[data-zoom]");
        if (shown) {
            // In a table, only a link to a memo or chapter closes it, which shows that.
            if (!e.target.closest("[data-zoom-table] table") || e.target.closest('a[href^="#"]'))
                close(shown);
            return;
        }
        if (!(e.target instanceof HTMLImageElement) || e.target.closest("a, [data-editor]") || !e.target.closest("[data-scroll]"))
            return;
        const memo = e.target.closest("[data-memo]");
        const zoom = zoomOf(memo);
        const img = zoom?.querySelector("[data-zoom-img]");
        if (!memo || !zoom || !img)
            return;
        img.src = e.target.currentSrc || e.target.src;
        img.alt = e.target.alt;
        // A diagram is drawn in lines, which stay sharp however large it gets.
        img.toggleAttribute("data-fill", e.target.hasAttribute("data-diagram"));
        img.toggleAttribute("data-light-panel", e.target.hasAttribute("data-light-panel"));
        open(memo, zoom, false);
    });
    // The button is a single one, put in the memo whose table is hovered, outside its
    // text, so that updates need not know of it.
    const button = document.createElement("button");
    button.type = "button";
    button.dataset.enlargeTable = "";
    button.title = "Enlarge table";
    button.setAttribute("aria-label", "Enlarge table");
    button.innerHTML =
        '<svg viewBox="0 0 16 16" class="fill-none stroke-current" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M9.5 2H14v4.5M14 2 9.5 6.5M6.5 14H2V9.5M2 14l4.5-4.5"/></svg>';
    let hovered = null;
    // hover shows the button at the table, or hides it: above its right corner, where
    // it covers no header, or if there is no room, in the corner of what is in view of
    // the table, which may be scrolled in the memo, its columns or its box.
    function hover(table) {
        hovered = table;
        const memo = table?.closest("[data-memo]");
        if (!table?.isConnected || !memo || !zoomOf(memo)) {
            hovered = null;
            button.remove();
            return;
        }
        let { top, right, bottom, left } = table.getBoundingClientRect();
        const start = top;
        let edge = 0; // above which nothing next to the table is in view
        for (let el = table; el && el !== memo; el = el.parentElement) {
            if (getComputedStyle(el).overflowX === "visible")
                continue;
            const view = el.getBoundingClientRect();
            const scale = view.width / el.offsetWidth || 1;
            if (!el.matches("table, [data-table-scroll]"))
                edge = Math.max(edge, view.top);
            top = Math.max(top, view.top);
            left = Math.max(left, view.left);
            right = Math.min(right, view.left + (el.clientLeft + el.clientWidth) * scale); // without the scrollbar
            bottom = Math.min(bottom, view.bottom);
        }
        if (button.parentElement !== memo)
            memo.append(button);
        button.hidden = bottom - top < 10 || right - left < 10;
        const card = memo.getBoundingClientRect();
        const scale = card.width / memo.offsetWidth || 1; // the canvas may be zoomed
        const height = button.offsetHeight;
        const above = start - height * scale >= edge;
        button.style.top = `${((above ? start : top) - card.top) / scale - memo.clientTop + (above ? -height : 2)}px`;
        button.style.right = `${(card.right - right) / scale - memo.clientLeft + 2}px`;
    }
    document.addEventListener("pointerover", (e) => {
        if (!(e.target instanceof Element) || button.contains(e.target) || e.buttons > 0)
            return;
        const table = e.target.closest("[data-content] table");
        if (table !== hovered)
            hover(table);
    });
    document.documentElement.addEventListener("pointerleave", (e) => {
        if (e.pointerType !== "touch")
            hover(null);
    });
    // Scroll events do not bubble.
    document.addEventListener("scroll", () => hovered && hover(hovered), { capture: true, passive: true });
    for (const change of ["live:refreshed", "table:resized", "fold:toggled"]) {
        document.addEventListener(change, () => hovered && hover(hovered));
    }
    button.addEventListener("click", () => {
        const memo = hovered?.closest("[data-memo]");
        const zoom = zoomOf(memo ?? null);
        if (!hovered || !memo || !zoom)
            return;
        zoom.querySelector("[data-zoom-table]").replaceChildren(hovered.cloneNode(true));
        open(memo, zoom, true);
        // Once the click has reached the memo, which it marks as seen.
        setTimeout(() => hover(null));
    });
    // Before the other listeners for Escape, which would shrink the memo.
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing)
            return;
        const zooms = [...document.querySelectorAll("[data-zoom]:not([hidden])")];
        if (zooms.length === 0)
            return;
        // One that has the focus, or else all.
        const focused = zooms.filter((z) => z.contains(document.activeElement));
        for (const zoom of focused.length ? focused : zooms)
            close(zoom);
        e.stopPropagation();
    }, { capture: true });
})();
// Columns: a memo's text flows into as few columns as it needs to be seen
// without scrolling, and as many as fit side by side, which input.css shows
// from the memo's data-cols. Text too long for those flows on into columns to
// the right (data-cols-flow), which scroll sideways. data-cols-room marks
// a memo with room for two, where the button to turn columns off and on shows.
//
// Wide tables: a maximised memo with a table wider than its text (data-wide) has
// one column unless the user turns columns on, and table.ts makes room for the
// table.
//
// Contents: a memo with headings (data-has-toc) can show a list of them
// (data-toc-open), left of the text where there is room, else floating over
// its top left corner.
//
// Split: a memo may have two areas with its text (split.ts). All this is
// done for each of them; memo is here either the memo or its right area (area.ts).
//
// The choices are kept in the browser. The attributes are on the memo rather
// than its text, which updates replace when it changes; they are kept (see
// copyAttributes), and worked out again when the memo's size or text changes.
(() => {
    const most = 8; // as in input.css
    const tocWidth = 224; // the most the contents take, in pixels
    const tocLeast = 144; // the least, left of the text
    const tocMargin = 12;
    const moreWidth = 20; // of a triangle beside flowing columns, as in columns.ts
    const endSize = 28; // of each button to an end of the text, as in memo.html
    const endsWidth = 2 * endSize + 6; // of both, with the gap between them
    const endsMargin = 8;
    const endsGap = 12; // below the buttons, to the composer
    const bandHeight = 4 + endSize + endsGap; // the 4 above them as in memo.html
    // What each memo was laid out for: its text element and its size.
    const done = new WeakMap();
    const px = (style, name) => Number.parseFloat(style.getPropertyValue(name)) || 0;
    // choice is a yes or no for each memo, no unless chosen, kept in the
    // browser under the name.
    function choice(name) {
        const chosen = new Map(); // on this page, over storage
        const key = (pane) => `${name}:${location.pathname}:${memoOf(pane).id}`;
        const get = (memo) => {
            const k = key(memo);
            if (!chosen.has(k)) {
                try {
                    chosen.set(k, localStorage.getItem(k) !== null);
                }
                catch {
                    chosen.set(k, false); // storage is off
                }
            }
            return chosen.get(k);
        };
        const set = (memo, on) => {
            const k = key(memo);
            chosen.set(k, on);
            try {
                if (on)
                    localStorage.setItem(k, "");
                else
                    localStorage.removeItem(k);
            }
            catch {
                // Storage is off or full: the choice lasts until the page is left.
            }
        };
        return { get, set };
    }
    const columnsOff = choice("columns-off");
    const columnsOn = choice("columns-on"); // for a memo with a wide table
    const tocOpen = choice("toc-open");
    // For the button of an entry of the contents that opens it in the right area.
    const besideIcon = '<svg viewBox="0 0 16 16" class="size-3.5 fill-none stroke-current stroke-[1.5]" stroke-linejoin="round" aria-hidden="true"><path d="M2 3h12v10H2z"/><path d="M8 3h6v10H8z" fill="currentColor"/></svg>';
    const fixed = (memo) => memoOf(memo).hasAttribute("data-maximised") || memoOf(memo).style.getPropertyValue("--h") !== "";
    // sizeOf returns what the layout of a memo depends on, besides its text:
    // its width and the most height its body can have.
    function sizeOf(memo) {
        const split = areaOf(memo) ? memo.style.getPropertyValue("--split") : "";
        return `${split} ${memo.clientWidth} ${fixed(memo) ? memo.clientHeight : getComputedStyle(memoOf(memo)).maxHeight}`;
    }
    const parts = (memo) => {
        const content = memo.querySelector("[data-content]");
        const body = content?.parentElement?.closest("[data-scroll]");
        const toc = memo.querySelector("[data-toc]");
        return content && body && toc ? { content, body, toc } : undefined;
    };
    // The headings of the content, not of the questions above it.
    const headingsOf = (content) => [...content.querySelectorAll("h1, h2, h3, h4")].filter((h) => !h.closest("[data-asked]"));
    // layoutAll lays out the memo's text, in both areas if it is split.
    function layoutAll(memo) {
        for (const pane of panesOf(memo)) {
            layout(pane);
            sizes.observe(pane);
        }
    }
    // layout lays the memo out, with what is being read staying in view.
    function layout(memo) {
        arrange(memo);
        keepPlace(memo);
        const body = memo.querySelector(":scope > [data-scroll]");
        if (body)
            placeHeads(body);
    }
    function arrange(memo) {
        const p = parts(memo);
        if (!p) {
            const content = memo.querySelector("[data-content]");
            if (content)
                placeWide(content);
            return showEnds(memo); // an agent memo
        }
        const changed = done.get(memo)?.content !== p.content;
        done.set(memo, { content: p.content, size: sizeOf(memo) });
        placeWide(p.content);
        columns(memo, p.content, p.body);
        if (changed)
            fill(memo, p.content, p.toc);
        place(memo, p.content, p.body, p.toc);
        showMore(memo);
        showEnds(memo);
        nameStrip(memo);
        prepareChapters(isArea(memo) || areaOf(memo) ? document : memo);
        // The height of the columns, and so their number, also changes without a
        // new layout, for example when the composer grows.
        // What is below the text counts for showEnds: "Show all" adds inputs there.
        for (const part of p.body.children)
            contents.observe(part);
        contents.observe(p.content);
        const composer = memo.querySelector(":scope > [data-composer]");
        if (composer)
            contents.observe(composer);
    }
    function columns(memo, content, body) {
        const left = content.scrollLeft;
        const at = endTurn(content);
        if (at !== left)
            forgetPlace(memo); // it goes to where the turn ends
        memo.toggleAttribute("data-cols-flow", false);
        memo.setAttribute("data-cols", "1");
        const wide = wideTables(content);
        // One that cannot be as narrow as a column turns them off by default.
        const tooWide = memoOf(memo).hasAttribute("data-maximised") && wide.some((t) => t.least);
        memo.toggleAttribute("data-wide", tooWide);
        memo.toggleAttribute("data-columns-off", tooWide ? !columnsOn.get(memo) : columnsOff.get(memo));
        const style = getComputedStyle(content);
        const gap = px(style, "--col-gap");
        const width = body.clientWidth - 2 * px(style, "--col-pad");
        const room = Math.min(most, Math.max(1, Math.floor((width + gap) / (px(style, "--col-w") + gap))));
        memo.toggleAttribute("data-cols-room", room > 1);
        const single = room < 2 || memo.hasAttribute("data-columns-off");
        placeTables(memoOf(memo), content, body, wide);
        if (single)
            return;
        // The height the body can have. A memo without a set height grows with
        // its content up to its max-height.
        const card = memoOf(memo);
        const tallest = fixed(memo)
            ? card.offsetHeight
            : Number.parseFloat(getComputedStyle(card).maxHeight) || card.offsetHeight;
        const space = body.clientHeight + tallest - card.offsetHeight;
        // Only the memo's own text has to fit, not the inputs below it.
        let cols = 1;
        let height = content.offsetHeight;
        while (height > space && cols < room) {
            memo.setAttribute("data-cols", String(cols + 1));
            if (cols === 1)
                placeTables(memoOf(memo), content, body, []); // they stay in their column
            const next = content.offsetHeight;
            if (next >= height) {
                // No better, for example for a single long image.
                memo.setAttribute("data-cols", String(cols));
                if (cols === 1)
                    placeTables(memoOf(memo), content, body, wide);
                return;
            }
            cols++;
            height = next;
        }
        if (height > space) {
            memo.toggleAttribute("data-cols-flow", true);
            content.scrollLeft = edge(content, at); // the columns may have moved
        }
    }
    // fill lists the headings of the text in the contents.
    function fill(memo, content, toc) {
        const headings = headingsOf(content);
        memo.toggleAttribute("data-has-toc", headings.length >= 2);
        const top = Math.min(...headings.map((h) => Number(h.tagName[1])));
        const list = toc.querySelector("[data-toc-list]");
        list?.replaceChildren(...headings.map((h, i) => {
            const item = document.createElement("li");
            const button = document.createElement("button");
            button.type = "button";
            button.dataset.tocEntry = String(i);
            button.dataset.tocChapter = h.dataset.chapter ?? "";
            button.textContent = h.textContent;
            button.title = h.textContent ?? "";
            button.style.setProperty("--level", String(Number(h.tagName[1]) - top));
            const beside = document.createElement("button");
            beside.type = "button";
            beside.dataset.tocBeside = "";
            beside.title = "Open in the right area";
            beside.setAttribute("aria-label", `Open “${h.textContent?.trim() ?? ""}” in the right area`);
            beside.innerHTML = besideIcon;
            item.append(button, beside);
            return item;
        }));
    }
    // setToc opens or closes the contents. Those of an area of a split memo are open
    // or not by themselves.
    function setToc(memo, open) {
        if (isArea(memo) || areaOf(memo))
            openContents(memo, open);
        else
            tocOpen.set(memo, open);
    }
    const strip = (pane) => pane.querySelector(":scope > [data-strip]");
    // The chapters gone to, as long as the user does not scroll: one near the end
    // of the text may not reach the top, where the chapter of the strip is else.
    const gone = new Map();
    // nameStrip writes on the strip of an area of a split memo which chapter it is
    // in: the last one that starts above the top of the view, or close below it.
    function nameStrip(pane) {
        const name = strip(pane)?.querySelector("[data-strip-name]");
        const p = name && parts(pane);
        if (!name || !p)
            return;
        const headings = headingsOf(p.content);
        const view = (flowing(pane) ? p.content : p.body).getBoundingClientRect();
        const first = flowing(pane) ? view.left + step(p.content) / 2 : view.right;
        const near = 48; // the margin above the first line, and then some
        let at = headings.find((h) => h.dataset.chapter && h.dataset.chapter === gone.get(pane));
        at ??= headings.findLast((h) => {
            const r = h.getClientRects()[0];
            if (!r)
                return false; // in a collapsed chapter
            return r.left < view.left || (r.left < first && r.top < view.top + near);
        });
        const text = at?.textContent?.trim() || "Start";
        if (name.textContent !== text)
            name.textContent = text;
    }
    // place shows or hides the contents and puts them left of the text, if
    // there is room for them there, or else over its top left corner. They are
    // not in the body, so they stay in place while it scrolls.
    function place(memo, content, body, toc) {
        const split = isArea(memo) || areaOf(memo) !== null;
        const open = memo.hasAttribute("data-has-toc") && (split ? contentsOpen(memo) : tocOpen.get(memo));
        strip(memo)?.querySelector("[data-toc-toggle]")?.setAttribute("aria-expanded", String(open));
        memo.toggleAttribute("data-toc-open", open);
        toc.hidden = !open;
        if (!open)
            return;
        const text = content.offsetLeft + Number.parseFloat(getComputedStyle(content).paddingLeft);
        // A wide table, image or code block would run into them there.
        const reach = wideReach(content);
        // Where the contents end if they are left of the text: also left of the
        // triangle beside flowing columns.
        const end = flowing(memo) ? content.offsetLeft - moreWidth : text - tocMargin;
        const side = end - tocMargin >= tocLeast && end <= text - reach;
        const width = side ? Math.min(tocWidth, end - tocMargin) : Math.min(tocWidth, body.clientWidth - 2 * tocMargin);
        toc.toggleAttribute("data-float", !side);
        Object.assign(toc.style, {
            top: `${body.offsetTop + (side ? tocMargin : tocMargin / 2)}px`,
            left: `${side ? end - width : tocMargin / 2}px`,
            width: `${width}px`,
            maxHeight: `${body.clientHeight - tocMargin}px`,
        });
    }
    // showMore shows the triangles beside flowing columns. They stand halfway up the
    // columns, outside the text, and move with it when that is scrolled up to see
    // the inputs below it.
    function showMore(memo) {
        const p = parts(memo);
        if (!p)
            return;
        const middle = p.content.clientHeight / 2 - p.body.scrollTop;
        placeArrows(memo, p.content, p.body.offsetTop + middle, flowing(memo) && middle >= 24); // half their height
    }
    // showEnds shows the buttons to the bottom and back to the top (data-to-ends):
    // the one to the top once the text is scrolled down by half of what is in view,
    // but at most 200 pixels, or flowing columns sideways; the one to the bottom
    // while the end is out of view. Each keeps its place when the other is not
    // shown. Left of them is the pill with the last input (data-last-input), while
    // that is out of view too. They stand above the composer, right of the text if there is room. If
    // not, they are in a band (data-band) across the text, which shows through it, and
    // the text scrolls further by as much (--ends-cover in input.css), so that
    // nothing is over its end.
    function showEnds(memo) {
        const ends = memo.querySelector(":scope > [data-to-ends]");
        const toBottom = ends?.querySelector("[data-to-bottom]");
        const toTop = ends?.querySelector("[data-to-top]");
        const content = memo.querySelector("[data-content]");
        const body = content?.parentElement?.closest("[data-scroll]");
        const last = body?.lastElementChild;
        if (!ends || !toBottom || !toTop || !content || !body || !last)
            return;
        const down = body.scrollTop > Math.min(body.clientHeight / 2, 200);
        const sideways = flowing(memo) && !down;
        let bottom = body.offsetTop + body.clientHeight;
        const composer = memo.querySelector(":scope > [data-composer]");
        if (composer)
            bottom = Math.min(bottom, composer.offsetTop);
        // How much longer the text is than what shows of it above the composer. Not
        // from scrollHeight, which changes when the composer of a card shows.
        const view = body.getBoundingClientRect();
        const scale = view.height / body.offsetHeight || 1; // the canvas may be zoomed
        const end = (last.getBoundingClientRect().bottom - view.top) / scale + body.scrollTop;
        const over = end - (bottom - body.offsetTop);
        // The text gets the room for the band as soon as it is too long by more than
        // that takes, so that its end does not move while it is scrolled.
        const long = over > bandHeight;
        const reach = long ? rightOf(content, body, true) : 0;
        const corner = body.clientWidth - endsWidth - endsMargin;
        // The band that the pill needs is there as long as the memo has one, so that
        // the text does not change its height when the pill goes.
        const pill = ends.querySelector("[data-last-input]");
        const cover = reach > corner || (pill && long) ? bandHeight : 0;
        memo.style.setProperty("--ends-cover", `${cover}px`);
        const wide = !sideways && reach > corner; // the band is needed without the pill
        const below = over + (sideways ? 0 : cover) - body.scrollTop > endsMargin;
        const right = flowing(memo) && content.scrollLeft < content.scrollWidth - content.clientWidth - 1;
        const top = down || (flowing(memo) && content.scrollLeft > 1);
        const more = ((long || flowing(memo)) && below) || right;
        toTop.classList.toggle("invisible", !top);
        toBottom.classList.toggle("invisible", !more);
        toTop.toggleAttribute("data-sideways", !down);
        toBottom.toggleAttribute("data-sideways", !below);
        // The pill shows until the input is in view above the band, with the reply, or
        // if it is too high for that, until it starts in the upper half.
        const input = pill && activePane(memoOf(memo)) === memo ? lastInput(body) : undefined;
        const reply = input?.querySelector("[data-reply]")?.firstElementChild ?? input?.firstElementChild;
        const room = bottom - body.offsetTop - bandHeight;
        const inputTop = input ? (input.getBoundingClientRect().top - view.top) / scale : 0;
        const replyEnd = reply ? (reply.getBoundingClientRect().bottom - view.top) / scale : 0;
        const preview = more && input !== undefined && replyEnd > room && inputTop > room / 2;
        ends.toggleAttribute("data-pill", preview);
        const band = wide || preview;
        // Beside flowing columns there is always room for one button, as for the
        // triangles, but maybe not for two: then one is above the other,
        // unless they are below the columns, as they are if the memo has the pill.
        const text = sideways ? rightOf(content, body, false) : reach;
        const stacked = sideways && !pill && text > corner;
        // Above the scrollbar of the columns.
        if (sideways) {
            const columns = pill ? content.offsetHeight + bandHeight : content.clientHeight;
            bottom = Math.min(bottom, body.offsetTop + columns - body.scrollTop);
        }
        const y = bottom - (band ? bandHeight : (stacked ? endsWidth : endSize) + endsGap);
        // A long draft may leave no room.
        ends.hidden = !(top || more) || y < body.offsetTop;
        if (ends.hidden)
            return;
        ends.toggleAttribute("data-band", band);
        ends.toggleAttribute("data-stacked", stacked);
        const x = Math.min(text + 2 * endsMargin, stacked ? body.clientWidth - endSize - endsMargin : corner);
        ends.style.top = `${y}px`;
        // The band across the text reaches from edge to edge; the one for the pill only
        // from where the text starts to the buttons, which stay where they are.
        const start = preview ? leftOf(content, body, !sideways) : 0;
        ends.style.left = `${body.offsetLeft + (wide ? 0 : preview ? start : x)}px`;
        ends.style.width = wide ? `${body.clientWidth}px` : preview ? `${x + endsWidth - start}px` : "";
        ends.style.paddingLeft = wide && preview ? `${start}px` : "";
        ends.style.paddingRight = preview && !wide ? "0" : "";
        // The wheel scrolls the text over them too, not the canvas.
        ends.onwheel = (e) => {
            if (e.ctrlKey || e.metaKey)
                return; // zooms
            e.preventDefault();
            body.scrollBy({ top: e.deltaMode === WheelEvent.DOM_DELTA_LINE ? 16 * e.deltaY : e.deltaY, behavior: "instant" });
        };
    }
    // rightOf returns where the text ends on the right, from the left of the
    // body: with all, also the inputs and chips below it, and what is wider than
    // the text, such as tables, images and code.
    function rightOf(content, body, all) {
        const view = body.getBoundingClientRect();
        const scale = view.width / body.offsetWidth || 1; // the canvas may be zoomed
        const right = (el) => (el.getBoundingClientRect().right - view.left) / scale + body.scrollLeft;
        const inner = (el) => right(el) - (Number.parseFloat(getComputedStyle(el).paddingRight) || 0);
        if (!all)
            return inner(content);
        // Flowing columns may have such parts out of view, further right.
        const wide = content.scrollWidth > content.clientWidth ? [] : content.querySelectorAll(wideParts);
        return Math.max(...[...body.children].map(inner), ...[...wide].map(right));
    }
    // leftOf returns where the text starts on the left, likewise.
    function leftOf(content, body, all) {
        const view = body.getBoundingClientRect();
        const scale = view.width / body.offsetWidth || 1;
        const left = (el) => (el.getBoundingClientRect().left - view.left) / scale + body.scrollLeft;
        const text = left(content) + Number.parseFloat(getComputedStyle(content).paddingLeft);
        return Math.max(0, Math.min(text, ...(all ? [...content.querySelectorAll(wideParts)].map(left) : [])));
    }
    const lastInput = (body) => [...body.querySelectorAll("[data-input]")].at(-1);
    const contents = new ResizeObserver((entries) => {
        for (const { target } of entries) {
            const memo = paneOf(target);
            if (!memo)
                continue;
            keepPlace(memo);
            showMore(memo);
            showEnds(memo);
        }
    });
    // Scroll events do not bubble. Both the text and the body around it scroll.
    document.addEventListener("scroll", (e) => {
        const memo = paneOf(e.target);
        if (!memo)
            return;
        if (flowing(memo))
            showMore(memo);
        showEnds(memo);
        nameStrip(memo);
    }, { capture: true, passive: true });
    // The left and right arrow keys turn the columns of a maximised memo by one,
    // or of the area used last if it is split,
    // except where they have a use of their own: in a field, a menu, the
    // transcript, or a table that scrolls sideways.
    document.addEventListener("keydown", (e) => {
        if (e.key !== "ArrowLeft" && e.key !== "ArrowRight")
            return;
        if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey)
            return;
        if (document.querySelector("#session-tip[data-full]"))
            return; // it covers the memo
        const open = document.querySelector("[data-memo][data-maximised]");
        const memo = open && activePane(open);
        const content = memo && flowing(memo) ? parts(memo)?.content : undefined;
        if (!memo || !content || !(e.target instanceof Element))
            return;
        if (typing(e) || e.target.closest("input, select, textarea, [popover], [role=menu], #session-tip"))
            return;
        if (open.querySelector(":scope > [data-zoom]:not([hidden])"))
            return; // it covers the text
        const table = e.target.closest("table");
        if (table && table.scrollWidth > table.clientWidth)
            return;
        e.preventDefault(); // the browser would scroll a focused text by a little
        turn(content, e.key === "ArrowLeft" ? -1 : 1);
    });
    // go scrolls to the heading: down to it, or in flowing columns across to
    // its column.
    function go(memo, heading, content, body, behavior = "smooth") {
        if (unfoldTo(heading))
            layoutAll(memoOf(memo)); // it was in a collapsed section
        gone.set(memo, heading.dataset.chapter);
        nameStrip(memo);
        const at = heading.getBoundingClientRect();
        if (flowing(memo)) {
            const view = content.getBoundingClientRect();
            const scale = view.width / content.offsetWidth || 1; // the canvas may be zoomed
            const pad = Number.parseFloat(getComputedStyle(content).paddingLeft);
            const left = content.scrollLeft + (at.left - view.left) / scale - pad;
            body.scrollTo({ top: 0, behavior });
            if (behavior === "smooth")
                turnTo(content, left);
            else
                content.scrollTo({ left: edge(content, left), behavior });
            return;
        }
        const view = body.getBoundingClientRect();
        const scale = view.height / body.offsetHeight || 1;
        body.scrollTo({ top: body.scrollTop + (at.top - view.top) / scale - tocMargin, behavior });
    }
    // reach goes to a chapter of the memo, expanded, and highlights it for a
    // moment. Agent memos have chapters too, though no contents.
    // With at, it scrolls the text back to there instead, also without a chapter.
    function reach(memo, slug, at) {
        const heading = slug ? headingOf(memo, slug) : null;
        const content = memo.querySelector("[data-content]");
        const body = content?.parentElement?.closest("[data-scroll]");
        if (!content || !body || (!heading && !at))
            return;
        // It may just have been maximised.
        if ((heading && unfold(heading)) || done.get(memo)?.size !== sizeOf(memo))
            layoutAll(memoOf(memo));
        if (at) {
            if (heading && unfoldTo(heading))
                layoutAll(memoOf(memo));
            body.scrollTo({ top: at.top, behavior: "instant" });
            content.scrollTo({ left: at.left, behavior: "instant" });
        }
        if (!heading)
            return;
        if (!at || !chapterInView(heading, body))
            go(memo, heading, content, body);
        flashChapter(memo, slug);
    }
    document.addEventListener("chapter:reach", (e) => {
        if (!(e.target instanceof HTMLElement) || !(e instanceof CustomEvent))
            return;
        const { slug, at } = e.detail;
        // In the area it was noted in, if the memo is still split.
        const pane = !at ? activePane(e.target) : ((at.right && areaOf(e.target)) || e.target);
        reach(pane, slug, at);
    });
    // goToEnd scrolls the text to its end (last) or its start.
    function goToEnd(memo, last, behavior) {
        const content = memo.querySelector("[data-content]");
        const body = content?.parentElement?.closest("[data-scroll]");
        body?.scrollTo({ top: last ? body.scrollHeight : 0, behavior });
        content?.scrollTo({ left: last ? content.scrollWidth : 0, behavior });
    }
    // goToInput scrolls down to the last input, with the reply below it.
    function goToInput(memo, behavior) {
        const body = memo.querySelector(":scope > [data-scroll]");
        const input = body && lastInput(body);
        if (!body || !input)
            return;
        const view = body.getBoundingClientRect();
        const scale = view.height / body.offsetHeight || 1; // the canvas may be zoomed
        const top = body.scrollTop + (input.getBoundingClientRect().top - view.top) / scale - tocMargin;
        body.scrollTo({ top, behavior });
    }
    // While the text glides to an end or the last input: an update that replaces it stops that, which
    // is likely just after the user has sent an input. It is then finished at once,
    // unless the user has done something else since.
    let going;
    for (const type of ["wheel", "pointerdown", "keydown"]) {
        document.addEventListener(type, () => {
            going = undefined;
            gone.clear();
        }, { capture: true, passive: true });
    }
    // relayout lays out the areas of the memo whose text or size changed, or all.
    function relayout(memo, all = false) {
        for (const pane of panesOf(memo)) {
            const last = done.get(pane);
            if (all || last?.content !== pane.querySelector("[data-content]") || last.size !== sizeOf(pane))
                layout(pane);
            sizes.observe(pane);
        }
    }
    // update lays out the memos whose text or size changed, or all of them.
    function update(all = false) {
        for (const memo of document.querySelectorAll("[data-memo]")) {
            syncSplit(memo);
            relayout(memo, all);
        }
    }
    // A memo is resized, maximised, or grows: lay it out if its width or the
    // height it may have changed. Columns change the height of a memo too.
    const sizes = new ResizeObserver((entries) => {
        for (const { target } of entries) {
            if (!(target instanceof HTMLElement) || !target.isConnected)
                continue;
            if (!isArea(target))
                syncSplit(target); // maximised, shrunk, or too narrow for two areas
            relayout(memoOf(target));
        }
    });
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        let memo = paneOf(e.target);
        if (!memo)
            return;
        // The title is of both areas.
        if (e.target.closest("header [data-to-top]"))
            memo = activePane(memo);
        // The title's text goes back to the top, like the button, but not once the
        // memo was dragged by it, or while an enlarged image or table covers the text.
        if (e.target.closest("header [data-to-top]") && (dragged || memo.querySelector(":scope > [data-zoom]:not([hidden])")))
            return;
        // A link to a chapter of the memo (chapter.ts). One to a chapter of another
        // memo has data-jump and is handled with the other memo chips below.
        const link = e.target.closest("a[data-to-chapter]:not([data-jump])");
        if (link) {
            if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)
                return;
            e.preventDefault();
            const slug = link.dataset.toChapter;
            trail.follow(link, memoOf(memo), slug, () => reach(memo, slug));
            return;
        }
        const toEnd = e.target.closest("[data-to-top], [data-to-bottom], [data-last-input]");
        if (toEnd) {
            const last = toEnd.matches("[data-to-bottom]");
            stopTurning(); // the arrow keys count from there
            const go = (behavior) => toEnd.matches("[data-last-input]") ? goToInput(memo, behavior) : goToEnd(memo, last, behavior);
            go("smooth");
            window.clearTimeout(going?.timer);
            going = { memo, go, timer: window.setTimeout(() => (going = undefined), 1000) };
            return;
        }
        const arrow = e.target.closest("[data-cols-more]");
        if (arrow) {
            // By as many columns as are in view.
            const content = parts(memo)?.content;
            const cols = Number(memo.dataset.cols) || 1;
            if (content)
                turn(content, arrow.dataset.colsMore === "left" ? -cols : cols);
        }
        else if (e.target.closest("[data-columns-toggle]")) {
            const off = memo.hasAttribute("data-columns-off");
            for (const pane of panesOf(memo)) {
                if (pane.hasAttribute("data-wide"))
                    columnsOn.set(memo, off);
                else
                    columnsOff.set(memo, !off);
            }
            layoutAll(memo);
        }
        else if (e.target.closest("[data-toc-toggle]")) {
            setToc(memo, !memo.hasAttribute("data-toc-open"));
            layout(memo);
        }
        else if (e.target.closest("[data-toc-close]")) {
            setToc(memo, false);
            layout(memo);
        }
        else {
            const entry = e.target.closest("[data-toc-entry]");
            const p = parts(memo);
            const heading = p && entry ? headingsOf(p.content)[Number(entry.dataset.tocEntry)] : undefined;
            if (!p || !heading)
                return;
            // Floating contents cover the text: out of the way once used. Before the
            // scrolling, which a new layout would cut short.
            if (p.toc.hasAttribute("data-float")) {
                setToc(memo, false);
                layout(memo);
            }
            go(memo, heading, p.content, p.body);
        }
    });
    // Flowing columns are scrolled sideways with the scrollbar under them (the
    // wheel keeps scrolling down), the triangles, the arrow keys, a touchpad or the
    // contents. However they are scrolled, they come to rest at the edge of a column.
    // Scroll events do not bubble.
    document.addEventListener("scrollend", (e) => {
        const content = e.target instanceof HTMLElement && e.target.matches("[data-content]") ? e.target : null;
        const memo = paneOf(content);
        if (content && memo)
            settle(content, flowing(memo));
    }, true);
    // Images have no height until they are loaded. Load events do not bubble.
    document.addEventListener("load", (e) => {
        const memo = e.target instanceof HTMLImageElement ? paneOf(e.target) : null;
        if (memo && e.target instanceof Element && e.target.closest("[data-content]"))
            layout(memo);
    }, true);
    document.addEventListener("live:refreshed", () => {
        update();
        if (going?.memo.isConnected)
            going.go("instant");
    });
    // A heading was collapsed or expanded: the text is shorter or longer.
    document.addEventListener("fold:toggled", (e) => {
        if (e.target instanceof HTMLElement)
            layoutAll(e.target);
    });
    // The user changed the width of a table, and so the height of the text.
    document.addEventListener("table:resized", (e) => {
        if (e.target instanceof HTMLElement)
            layoutAll(e.target);
    });
    // Fonts change the height of the text.
    void document.fonts.ready.then(() => update(true));
    startSplit(layoutAll, showEnds, (entry, pane, behavior) => {
        const p = parts(pane);
        const heading = p && headingsOf(p.content)[Number(entry.dataset.tocEntry)];
        if (heading)
            go(pane, heading, p.content, p.body, behavior);
    });
    update();
})();
// The session bar: pointing at an agent's circle opens a tooltip to the right
// of the bar that streams the agent's transcript. A click pins the tooltip. The circles are
// replaced when the page updates, so the listeners are on the document and a
// circle is remembered by its ID.
//
// Maximised (data-full), the tooltip covers the canvas, as a maximised memo does,
// until its button or Escape shrinks it again, or something shows a memo, which it
// would cover (shrinkTranscript). It then stays open when the user clicks
// elsewhere, and a click on another circle shows that agent in it. Its transcript
// is in columns like a memo's text: as few as it needs, side by side as many as
// fit, and more to the right (data-flow). It fills them one after the other, so
// that what is there stays in place while more is added at the end.
const shrinkTranscript = (() => {
    const tip = document.getElementById("session-tip");
    const head = tip?.querySelector("[data-tip-head]");
    const body = tip?.querySelector("[data-tip-body]");
    const entries = tip?.querySelector("[data-tip-entries]");
    const partial = tip?.querySelector("[data-tip-partial]");
    const none = tip?.querySelector("[data-tip-none]");
    const background = tip?.querySelector("[data-tip-background]");
    const bar = tip?.querySelector("[data-tip-bar]");
    const canvas = document.querySelector("main")?.parentElement;
    const sessionBar = document.getElementById("agent-bar");
    if (!sessionBar || !tip || !head || !body || !entries || !partial || !none || !background || !bar || !canvas)
        return () => { };
    let shown = ""; // ID of the circle whose transcript is shown
    let url = ""; // of the transcript shown: the agent's, or one of its helpers'
    let cards = []; // of the agent's helpers
    let pinned = false;
    let beside = sessionBar; // what it is to the right of: the bar, or the sidebar it was opened from
    let stream;
    let hiding;
    let next = ""; // ID of a circle pointed at while the tooltip of another one is open
    let switching;
    const circleAt = (target) => target instanceof Element ? target.closest("[data-session]") : null;
    const inTip = (target) => target instanceof Node && tip.contains(target);
    // tell says whose transcript is shown, for the group its circle is in
    // (inactive.ts).
    const tell = () => document.dispatchEvent(new CustomEvent("session:shown", { detail: shown }));
    // show opens the tooltip of an agent, or keeps it open. It shows the agent's
    // transcript, or that of its helper at the URL given.
    function show(circle, helper = "") {
        clearTimeout(hiding);
        hiding = undefined;
        dontSwitch();
        if (shown !== circle.id) {
            if (full()) {
                // It stays, with what it showed, until the other transcript is there.
                cards = [];
                bar.replaceChildren();
            }
            else {
                hide();
            }
            shown = circle.id;
            tell();
            load(helper || (circle.dataset.session ?? ""));
        }
        else if (helper && helper !== url) {
            load(helper);
        }
    }
    // switchTo shows another agent once the pointer has rested on its circle: on
    // the way to the open tooltip, it passes the circles in between.
    function switchTo(id) {
        clearTimeout(hiding);
        hiding = undefined;
        if (next === id)
            return;
        dontSwitch();
        next = id;
        switching = window.setTimeout(() => {
            const circle = document.getElementById(id); // an update may have replaced it
            if (circle)
                show(circle);
        }, 150);
    }
    function dontSwitch() {
        clearTimeout(switching);
        next = "";
    }
    // load streams the transcript at the URL into the open tooltip. What it showed
    // before stays until the first event, so that it does not flicker.
    function load(from) {
        stream?.close();
        url = from;
        let fresh = true;
        stream = new EventSource(from);
        stream.addEventListener("head", (e) => {
            if (fresh) {
                for (const el of [entries, partial, background])
                    el.replaceChildren();
                none.hidden = true;
                fresh = false;
                setEnded(true);
            }
            // The list of the agent's memos stays scrolled as it is.
            const top = head.querySelector("[data-tip-memos]")?.scrollTop ?? 0;
            const menu = openMenu();
            const onFollow = document.activeElement?.matches("[data-tip-follow]");
            const focused = menu?.contains(document.activeElement) ? document.activeElement.value : undefined;
            head.innerHTML = e.data;
            setEnded(ended); // on the new button
            if (onFollow)
                head.querySelector("[data-tip-follow]")?.focus({ preventScroll: true });
            tip.hidden = false;
            if (full() && head.querySelector("[data-no-transcript]"))
                maximise(false); // a CLI session
            const memos = head.querySelector("[data-tip-memos]");
            if (memos)
                memos.scrollTop = top;
            place();
            if (menu) {
                const again = head.querySelector("[data-effort-menu]");
                again?.showPopover();
                if (focused !== undefined)
                    again?.querySelector(`button[value="${CSS.escape(focused)}"]`)?.focus();
            }
        });
        stream.addEventListener("entries", (e) => update(() => append(e.data)));
        let first = true;
        stream.addEventListener("helpers", (e) => {
            const left = bar.querySelector("[data-tip-helpers]")?.scrollLeft ?? 0;
            const focused = bar.contains(document.activeElement)
                ? document.activeElement.dataset.showTranscript
                : undefined;
            bar.innerHTML = e.data;
            cards = [...bar.querySelectorAll("template[data-helper-card]")];
            const row = bar.querySelector("[data-tip-helpers]");
            if (row)
                row.scrollLeft = left;
            if (first)
                bar.querySelector('[aria-pressed="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
            first = false;
            if (focused) {
                const again = `[data-show-transcript="${CSS.escape(focused)}"]`;
                bar.querySelector(again)?.focus({ preventScroll: true });
            }
            update(placeCards);
        });
        stream.addEventListener("background", (e) => {
            const focused = background.contains(document.activeElement);
            const top = background.querySelector("ul")?.scrollTop ?? 0;
            update(() => {
                background.innerHTML = e.data;
                tellTimes();
            });
            const list = background.querySelector("ul");
            if (list)
                list.scrollTop = top;
            if (focused)
                background.querySelector("button")?.focus({ preventScroll: true });
        });
        stream.addEventListener("partial", (e) => update(() => (partial.innerHTML = e.data)));
    }
    function hide() {
        clearTimeout(hiding);
        hiding = undefined;
        dontSwitch();
        stream?.close();
        stream = undefined;
        shown = url = "";
        tell();
        cards = [];
        pin(false);
        maximise(false);
        beside = sessionBar;
        tip.hidden = true;
        for (const el of [head, entries, partial, background, bar])
            el.replaceChildren();
        none.hidden = true;
    }
    // tellTimes writes how long the commands in the background have been running.
    function tellTimes() {
        for (const el of background.querySelectorAll("[data-since]")) {
            const minutes = Math.floor((Date.now() - Number(el.dataset.since)) / 60_000);
            const hours = Math.floor(minutes / 60);
            el.textContent = minutes < 1 ? "< 1 min" : hours < 1 ? `${minutes} min` : `${hours} h ${minutes % 60} min`;
        }
    }
    window.setInterval(tellTimes, 5_000);
    function pin(on) {
        pinned = on;
        tip.toggleAttribute("data-pinned", on);
    }
    // place puts the tooltip to the right of the bar or the sidebar, level with its
    // circle as far as it fits into the window, or maximised over the canvas.
    function place() {
        const circle = document.getElementById(shown);
        if (!circle || tip.hidden)
            return;
        if (full()) {
            const over = canvas.getBoundingClientRect();
            // The margins of a maximised memo (input.css).
            tip.style.left = `calc(${over.left + 8}px + var(--bar-edge))`;
            tip.style.top = `${over.top + 4}px`;
            tip.style.right = `${document.documentElement.clientWidth - over.right + 4}px`;
            tip.style.bottom = `${window.innerHeight - over.bottom + 4}px`;
            layout();
            placeMenu();
            return;
        }
        // A sidebar closed since has no size.
        // The bar may still slide in, so its place is not the one it will have.
        const left = Math.max(sessionBar.offsetLeft + sessionBar.offsetWidth, beside.getBoundingClientRect().right) + 8;
        const top = circle.getBoundingClientRect().top;
        tip.style.left = `${Math.max(8, Math.min(left, window.innerWidth - tip.offsetWidth - 8))}px`;
        tip.style.top = `${Math.max(8, Math.min(top, window.innerHeight - tip.offsetHeight - 8))}px`;
        placeMenu();
    }
    // openMenu returns the menu of the effort levels if it is open.
    const openMenu = () => head.querySelector("[data-effort-menu]:popover-open");
    // placeMenu puts the open menu below its button, inside the window.
    function placeMenu() {
        const menu = openMenu();
        const at = head.querySelector("[data-effort-button]")?.getBoundingClientRect();
        if (!menu || !at)
            return;
        menu.style.left = `${Math.max(8, Math.min(at.left, window.innerWidth - menu.offsetWidth - 8))}px`;
        menu.style.top = `${Math.max(8, Math.min(at.bottom + 4, window.innerHeight - menu.offsetHeight - 8))}px`;
    }
    // toggle comes after the menu is shown, but before it is painted. It doesn't
    // bubble, so this listens on the way down.
    tip.addEventListener("toggle", placeMenu, true);
    tip.addEventListener("submit", () => openMenu()?.hidePopover());
    // update changes the transcript and keeps its end in view, unless the user
    // has scrolled up, or maximised, turned that off.
    function update(change) {
        if (!full())
            ended = atEnd();
        change();
        none.hidden = entries.childElementCount > 0 || partial.childElementCount > 0;
        layout();
        if (ended)
            toEnd();
        placeMenu(); // the tooltip may have grown
    }
    // Whether the end is kept in view: if it was when the transcript was last
    // scrolled or changed, or maximised, while the button for it (data-tip-follow)
    // is on. That goes off when the user scrolls back, and on only with a click, or
    // when another transcript is shown.
    let ended = true;
    function setEnded(on) {
        ended = on;
        head.querySelector("[data-tip-follow]")?.setAttribute("aria-pressed", String(on));
    }
    const full = () => tip.hasAttribute("data-full");
    const inColumns = () => tip.hasAttribute("data-columns");
    const flowing = () => tip.hasAttribute("data-flow");
    // toGo returns how far the end is from what is in view.
    function toGo() {
        if (inColumns())
            return body.scrollWidth - restsAt(body) - body.clientWidth;
        return body.scrollHeight - body.scrollTop - body.clientHeight;
    }
    const atEnd = () => toGo() < 30;
    function toEnd() {
        if (!inColumns())
            body.scrollTop = body.scrollHeight;
        else if (toGo() > 1) {
            stopTurning();
            body.scrollTo({ left: body.scrollWidth, behavior: "instant" });
        }
    }
    // One choice for all agents, kept in the browser: they come and go.
    const columnsKey = "transcript-columns-off";
    let columnsOff = false;
    try {
        columnsOff = localStorage.getItem(columnsKey) !== null;
    }
    catch {
        // Storage is off: the choice lasts until the page is left.
    }
    // layout puts a maximised transcript into columns, unless the user turned them
    // off or there is room for one only.
    function layout() {
        const style = getComputedStyle(body);
        const px = (name) => Number.parseFloat(style.getPropertyValue(name)) || 0;
        const by = px("--col-w") + px("--col-gap");
        // The room for the triangles is always left free, so that all columns have
        // the same width whether there are more or not.
        const room = full() ? Math.floor((tip.clientWidth - 2 * px("--col-side") - 2 * px("--col-pad") + px("--col-gap")) / by) : 1;
        tip.toggleAttribute("data-cols-room", room > 1);
        tip.toggleAttribute("data-columns-off", columnsOff);
        const columns = room > 1 && !columnsOff;
        // It scrolls the other way then, so the place in it is found again below.
        const place = columns !== inColumns() ? placeOf(ended) : undefined;
        if (place) {
            stopTurning();
            tip.toggleAttribute("data-columns", columns);
            body.scrollTo({ left: 0, top: 0, behavior: "instant" });
        }
        let flow = false;
        if (columns) {
            if (!body.style.getPropertyValue("--cols"))
                body.style.setProperty("--cols", String(room));
            // The number needed is seen from where the last entry ends.
            const last = [partial, entries, none].find((el) => el.childNodes.length > 0 && el.getClientRects().length > 0);
            const text = last?.lastElementChild ?? last;
            const start = body.getBoundingClientRect().left + px("--col-pad") - body.scrollLeft;
            const needed = text ? Math.max(1, Math.ceil((text.getBoundingClientRect().right - start - 1) / by)) : 1;
            flow = needed > room;
            const cols = String(Math.min(needed, room));
            if (body.style.getPropertyValue("--cols") !== cols)
                body.style.setProperty("--cols", cols);
        }
        else {
            body.style.removeProperty("--cols");
        }
        tip.toggleAttribute("data-flow", flow);
        if (place)
            goTo(place);
        showArrows();
    }
    const showArrows = () => placeArrows(tip, body, body.offsetTop + body.clientHeight / 2, flowing());
    function placeOf(end) {
        const view = body.getBoundingClientRect();
        const first = [...entries.children].find((entry) => {
            const at = entry.getBoundingClientRect();
            return inColumns() ? at.right > view.left + 1 : at.bottom > view.top + 1;
        });
        return { end, first };
    }
    function goTo({ end, first }) {
        if (end)
            toEnd();
        else if (first)
            scrollToEntry(first);
    }
    function keepPlace(change) {
        const was = full();
        const place = placeOf(atEnd());
        if (!was)
            setEnded(place.end);
        stopTurning();
        change();
        goTo(place);
        if (!full())
            ended = place.end;
        showArrows();
    }
    // scrollToEntry scrolls to where the entry starts.
    function scrollToEntry(entry) {
        const at = entry.getClientRects()[0];
        const view = body.getBoundingClientRect();
        if (!at)
            return;
        if (inColumns()) {
            const pad = Number.parseFloat(getComputedStyle(body).paddingLeft);
            body.scrollTo({ left: edge(body, body.scrollLeft + at.left - view.left - pad), behavior: "instant" });
        }
        else {
            body.scrollTo({ top: body.scrollTop + at.top - view.top - 10, behavior: "instant" });
        }
    }
    // maximise maximises the tooltip or shrinks it. What it covers can't be used.
    function maximise(on) {
        if (on === full())
            return;
        if (on) {
            closeSettings();
            closeSidebar();
        }
        keepPlace(() => {
            tip.toggleAttribute("data-full", on);
            canvas.inert = on;
            if (on)
                return place();
            for (const side of ["left", "top", "right", "bottom"])
                tip.style.removeProperty(side);
            layout();
            place();
        });
    }
    tip.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const arrow = e.target.closest("[data-cols-more]");
        if (e.target.closest("[data-tip-maximise]")) {
            maximise(!full());
        }
        else if (e.target.closest("[data-tip-follow]")) {
            setEnded(!ended);
            if (ended)
                toEnd();
        }
        else if (e.target.closest("[data-tip-columns]")) {
            columnsOff = !columnsOff;
            try {
                if (columnsOff)
                    localStorage.setItem(columnsKey, "");
                else
                    localStorage.removeItem(columnsKey);
            }
            catch {
                // As above.
            }
            keepPlace(layout);
        }
        else if (arrow) {
            // By as many columns as are in view.
            const cols = Number(body.style.getPropertyValue("--cols")) || 1;
            turnBy(arrow.dataset.colsMore === "left" ? -cols : cols);
        }
    });
    // Turned to the left, the end is no longer kept in view from the start, so that an
    // update does not stop it.
    function turnBy(cols) {
        if (cols < 0)
            setEnded(false);
        turn(body, cols);
    }
    // The left and right arrow keys turn the columns by one, except where they have
    // a use of their own.
    document.addEventListener("keydown", (e) => {
        if ((e.key !== "ArrowLeft" && e.key !== "ArrowRight") || !flowing())
            return;
        if (e.defaultPrevented || e.isComposing || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey)
            return;
        if (!(e.target instanceof Element) || typing(e) || e.target.closest("input, select, textarea, [popover], [role=menu]"))
            return;
        const table = e.target.closest("table");
        if (table && table.scrollWidth > table.clientWidth)
            return;
        e.preventDefault();
        turnBy(e.key === "ArrowLeft" ? -1 : 1);
    });
    body.addEventListener("scroll", () => {
        // While the end is kept in view, only the user scrolls away from it.
        if (!full())
            ended = atEnd();
        else if (ended && toGo() > 2)
            setEnded(false);
        if (flowing())
            showArrows();
    }, { passive: true });
    body.addEventListener("scrollend", (e) => e.target === body && settle(body, flowing()));
    // What changes the length of a maximised transcript, other than an update: a
    // clip (clip.ts, whose listener runs first) or a folded message is opened or
    // closed, or an image is loaded. One that was closed may have started in a column
    // further left. If one that was opened pushes the end out of view, the user is
    // reading it, so the end is no longer kept in view.
    function resized(clip) {
        if (!full())
            return;
        layout();
        const at = clip?.getClientRects()[0];
        if (!clip && ended)
            toEnd();
        else if (clip && ended && toGo() > 2)
            setEnded(false);
        if (inColumns() && at && at.right < body.getBoundingClientRect().left + 1)
            scrollToEntry(clip);
        showArrows();
    }
    document.addEventListener("click", (e) => {
        const toggle = e.target instanceof Element ? e.target.closest("[data-clip-toggle]") : null;
        if (toggle && inTip(toggle))
            resized(toggle.closest("[data-clip]"));
    });
    body.addEventListener("toggle", (e) => e.target instanceof HTMLDetailsElement && resized(e.target), true);
    body.addEventListener("load", () => resized(), true);
    // The tooltip grows with its transcript, and maximised it gets another size
    // with the window, and the transcript also when the head or the bars change.
    const sizes = new ResizeObserver(() => {
        place();
        if (!full())
            return;
        if (ended)
            toEnd();
        else if (flowing())
            body.scrollTo({ left: edge(body, restsAt(body)), behavior: "instant" });
        showArrows();
    });
    sizes.observe(canvas);
    sizes.observe(body);
    // append adds entries and puts results into their calls, which may have
    // been made in parallel.
    function append(html) {
        entries.insertAdjacentHTML("beforeend", html);
        for (const result of entries.querySelectorAll(":scope > [data-result]")) {
            const id = CSS.escape(result.dataset.result ?? "");
            entries.querySelector(`:scope > [data-call="${id}"] [data-result-slot]`)?.append(result);
        }
        // A step starts once all calls of the one before have returned, so a call
        // without a result before it was cut off.
        const steps = entries.querySelectorAll("[data-step]");
        const last = steps[steps.length - 1];
        for (const call of entries.querySelectorAll(":scope > [data-waiting]")) {
            const over = last && !call.contains(last) && call.compareDocumentPosition(last) & Node.DOCUMENT_POSITION_FOLLOWING;
            if (over || call.querySelector("[data-result]"))
                delete call.dataset.waiting;
        }
        measureClips(entries);
        placeCards();
    }
    // placeCards puts the card of each helper at the call that started it, in
    // place of the call if that was of the Agent tool.
    function placeCards() {
        for (const card of cards) {
            const id = CSS.escape(card.dataset.helperCard ?? "");
            const call = entries.querySelector(`:scope > [data-call="${id}"]`);
            const slot = call?.querySelector("[data-helper-slot]");
            if (!call || !slot || slot.innerHTML === card.innerHTML)
                continue;
            const focused = slot.contains(document.activeElement);
            slot.innerHTML = card.innerHTML;
            if (focused)
                slot.querySelector("button")?.focus({ preventScroll: true });
            if (call.matches("[data-call-agent]"))
                call.dataset.carded = "";
        }
    }
    document.addEventListener("pointerover", (e) => {
        if (pinned || e.pointerType === "touch")
            return; // a tap is a click
        const circle = circleAt(e.target);
        if (circle && shown && shown !== circle.id)
            return switchTo(circle.id);
        dontSwitch();
        if (circle) {
            show(circle);
        }
        else if (inTip(e.target)) {
            clearTimeout(hiding);
            hiding = undefined;
        }
        else if (shown && hiding === undefined) {
            // Leave time to move from the circle into the tooltip.
            hiding = window.setTimeout(hide, 250);
        }
    });
    document.documentElement.addEventListener("pointerleave", () => {
        dontSwitch();
        if (!pinned && shown)
            hiding ??= window.setTimeout(hide, 250);
    });
    document.addEventListener("click", (e) => {
        // The agent or one of its helpers, in the tooltip: show that transcript.
        const other = e.target instanceof Element ? e.target.closest("[data-show-transcript]") : null;
        if (other && inTip(other)) {
            pin(true);
            if (other.dataset.showTranscript !== url)
                load(other.dataset.showTranscript ?? "");
            return;
        }
        // An agent or helper named in the updates sidebar: show its transcript,
        // pinned, next to the sidebar.
        const chip = e.target instanceof Element ? e.target.closest("[data-open-session]") : null;
        const named = chip ? document.getElementById(chip.dataset.openSession ?? "") : null;
        if (named?.matches("[data-session]")) {
            named.scrollIntoView({ block: "nearest", inline: "nearest" });
            show(named, chip.dataset.openHelper || named.dataset.session);
            pin(true);
            beside = chip.closest("#updates, #archive") ?? sessionBar;
            place();
            return;
        }
        const circle = circleAt(e.target);
        if (circle) {
            const unpin = pinned && shown === circle.id;
            if (unpin)
                maximise(false);
            beside = sessionBar;
            show(circle);
            place();
            pin(!unpin);
        }
        else if (inTip(e.target)) {
            pin(true); // reading, for example opening a result
        }
        else if (shown && !full()) {
            hide();
        }
    });
    // Open on focus only when the user tabbed to a circle: a page update gives
    // the focus back to it too.
    let tabbed = false;
    document.addEventListener("focusin", (e) => {
        const circle = circleAt(e.target);
        if (circle && tabbed && !pinned)
            show(circle);
        tabbed = false;
    });
    document.addEventListener("keydown", (e) => {
        tabbed = e.key === "Tab";
        // With the menu open, Escape closes only that, which the browser does.
        if (e.key !== "Escape" || !shown || openMenu())
            return;
        if (full())
            maximise(false);
        else
            hide();
    });
    window.addEventListener("resize", place);
    // A hidden page gives up the transcript stream, for the same reason as the
    // live updates (see live above), and opens it again when it is shown.
    let away;
    document.addEventListener("visibilitychange", () => {
        if (document.hidden) {
            if (shown)
                away = { id: shown, url, pinned, full: full() };
            hide();
            return;
        }
        const circle = away && document.getElementById(away.id);
        if (circle && away.pinned) {
            show(circle, away.url);
            pin(true);
            maximise(away.full);
        }
        away = undefined;
    });
    document.addEventListener("live:refreshed", () => {
        // The agent is gone, for example after a reset of the agents.
        if (shown && !document.getElementById(shown))
            hide();
        place();
    });
    return () => maximise(false);
})();
// Showing a memo from its chip (memoChip in memoref.go, marked data-jump), or
// one just restored from the archive: the canvas scrolls until the memo is in
// the middle of the view (its top, if it is higher than the view), brings it
// to the front and lets it flash. An open sidebar stays, so that the user can go
// on in its list, and the middle is that of what it leaves free; but it closes if
// the canvas can't scroll the memo out from under it. While a memo is maximised, a chip maximises
// the other one instead. If the chip is of a chapter, the memo then goes to it.
// A click with a modifier key is left to the browser. The trail (trail.ts)
// goes to memos the same way, and back to what the window showed.
const { showMemo, visit, restore } = (() => {
    const view = document.querySelector("main");
    const canvas = document.getElementById("canvas");
    let flashing;
    function flash(memo) {
        for (const other of document.querySelectorAll("[data-flash]"))
            other.removeAttribute("data-flash");
        void memo.offsetWidth; // start the animation again if it was running
        memo.toggleAttribute("data-flash", true);
        clearTimeout(flashing);
        flashing = window.setTimeout(() => memo.removeAttribute("data-flash"), 1600);
    }
    function showMemo(memo) {
        if (!view)
            return;
        shrinkTranscript();
        closeSettings();
        const open = document.querySelector("[data-maximised]");
        if (open && open !== memo)
            shrinkMemo(open);
        const box = view.getBoundingClientRect();
        const at = memo.getBoundingClientRect();
        const margin = 24;
        // scrollTo returns how far to scroll to the right of something that covers
        // the left of the view, as far as the canvas reaches.
        const scrollTo = (cover) => {
            const to = view.scrollLeft + at.left + at.width / 2 - (box.left + (cover + box.width) / 2);
            return Math.max(0, Math.min(to, view.scrollWidth - view.clientWidth)) - view.scrollLeft;
        };
        const cover = coveredBySidebar(view);
        let dx = scrollTo(cover);
        if (cover > 0 && at.left - dx < box.left + cover) {
            closeSidebar();
            dx = scrollTo(0);
        }
        const dy = at.height + 2 * margin > box.height ? at.top - box.top - margin : at.top + at.height / 2 - (box.top + box.height / 2);
        view.scrollBy({ left: dx, top: dy, behavior: "smooth" });
        memo.dispatchEvent(new Event("memo:raise", { bubbles: true }));
        flash(memo);
    }
    // visit goes to the memo, or the chapter of it, from the link, if there is one.
    function visit(memo, slug, link) {
        shrinkTranscript();
        closeSettings();
        // While a memo is maximised, a memo chip (memoChip in memoref.go)
        // maximises the memo it links to in its place. In an agent's tooltip, the
        // chip of an agent memo always does, and that of a chapter of one anywhere,
        // as its card shows only the title.
        const open = document.querySelector("[data-maximised]");
        const agentMemo = memo.matches("[data-agent-memo]") && (slug || link?.closest("#session-tip"));
        if ((!link || link.matches(".memo-ref")) && (open || agentMemo) && open !== memo) {
            if (open)
                shrinkMemo(open);
            memo.scrollIntoView();
            maximiseMemo(memo);
        }
        else {
            showMemo(memo);
        }
        if (slug)
            memo.dispatchEvent(new CustomEvent("chapter:reach", { bubbles: true, detail: { slug } }));
    }
    // restore shows what the window showed, and marks the memo, or its chapter.
    function restore(to, memo, slug) {
        if (!view)
            return;
        shrinkTranscript();
        closeSettings();
        const open = document.querySelector("[data-maximised]");
        const next = to.maximised ? document.getElementById(to.maximised) : null;
        if (open !== next) {
            if (open)
                shrinkMemo(open);
            if (next?.matches("[data-memo]"))
                maximiseMemo(next);
        }
        if (to.zoom === zoom.level()) {
            const zero = canvas ? originOf(canvas) : { x: 0, y: 0 };
            view.scrollTo({ left: to.x + zero.x * to.zoom, top: to.y + zero.y * to.zoom + view.getBoundingClientRect().top, behavior: "instant" });
        }
        if (!memo)
            return;
        memo.dispatchEvent(new Event("memo:raise", { bubbles: true }));
        if (!memo.hasAttribute("data-maximised")) {
            // The memo was moved since, or the canvas zoomed.
            const box = view.getBoundingClientRect();
            const at = memo.getBoundingClientRect();
            if (at.right < box.left + coveredBySidebar(view) || at.left > box.right || at.bottom < box.top || at.top > box.bottom || to.zoom !== zoom.level()) {
                showMemo(memo);
            }
        }
        memo.dispatchEvent(new CustomEvent("chapter:reach", { bubbles: true, detail: { slug, at: to } }));
        if (!slug || !headingOf(memo, slug))
            flash(memo);
    }
    document.addEventListener("click", (e) => {
        const link = e.target instanceof Element ? e.target.closest("[data-jump]") : null;
        if (!link || !view || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey)
            return;
        const memo = document.getElementById(link.dataset.jump ?? "");
        if (!memo?.matches("[data-memo]"))
            return;
        e.preventDefault();
        const slug = link.dataset.toChapter;
        trail.follow(link, memo, slug, () => visit(memo, slug, link));
    });
    return { showMemo, visit, restore };
})();
// The button at the right end of every memo chip (memoChipCopy in memoref.go)
// copies the memo's ID.
document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element))
        return;
    const copy = e.target.closest("[data-copy-memo]");
    if (copy) {
        navigator.clipboard.writeText(copy.dataset.copyMemo ?? "").then(() => {
            copy.toggleAttribute("data-copied", true);
            setTimeout(() => copy.removeAttribute("data-copied"), 1200);
        }, () => alert("Could not copy."));
    }
});
// The checkboxes of the updates sidebar: which rows it shows (input.css). The
// choice is kept in the browser, for each idea; until there is one, the boxes
// are as in updates.html.
(() => {
    const sidebar = document.getElementById("updates");
    if (!sidebar)
        return;
    const key = `updates-shown:${location.pathname}`;
    const boxes = [...sidebar.querySelectorAll("[data-updates-show]")];
    const apply = () => {
        for (const box of boxes)
            sidebar.toggleAttribute(`data-${box.dataset.updatesShow}`, box.checked);
    };
    try {
        const shown = localStorage.getItem(key)?.split(" ");
        if (shown)
            for (const box of boxes)
                box.checked = shown.includes(box.dataset.updatesShow);
    }
    catch {
        // Storage is off.
    }
    sidebar.addEventListener("change", (e) => {
        if (!(e.target instanceof HTMLInputElement) || !boxes.includes(e.target))
            return;
        apply();
        const shown = boxes.filter((box) => box.checked).map((box) => box.dataset.updatesShow);
        try {
            localStorage.setItem(key, shown.join(" ")); // also if none is ticked
        }
        catch {
            // Storage is off or full: the choice lasts until the page is left.
        }
    });
    apply();
})();
// The runners in the settings (settings.html): a change to a checkbox
// or radio is saved at once. If the server refuses it, the form goes back to
// what it showed and the notice says why; otherwise the update that follows
// redraws the form as stored. The form is replaced on updates, so the
// listener is on the document.
document.addEventListener("change", async (e) => {
    const form = e.target instanceof Element ? e.target.closest("form[data-settings-runners]") : null;
    if (!form)
        return;
    const notice = document.getElementById("settings-runners-notice");
    const say = (text) => {
        if (!notice)
            return;
        notice.textContent = text;
        notice.hidden = text === "";
    };
    say("");
    // Unticking the default makes the first other allowed runner the default.
    const rows = [...form.querySelectorAll("[data-runner]")];
    const allowed = (row) => row.querySelector("input[name=allowed]")?.checked ?? false;
    const radio = (row) => row.querySelector("input[name=default]");
    const def = rows.find((row) => radio(row)?.checked);
    if (def && !allowed(def)) {
        const next = rows.find((row) => row.hasAttribute("data-configured") && allowed(row));
        if (next)
            radio(next).checked = true;
    }
    const data = new FormData(form);
    try {
        const res = await fetch(form.action, { method: "POST", body: new URLSearchParams(data) });
        if (res.ok)
            return;
        say((await res.text()).trim() || `Not saved: ${res.statusText}`);
    }
    catch {
        say("Could not reach the app. The change was not saved.");
    }
    form.reset();
});
// The effort levels in the settings, saved like the runners. Only the
// one that changed is sent, so that the other keeps following the app's default
// until the user chooses it.
document.addEventListener("change", async (e) => {
    const input = e.target instanceof HTMLInputElement ? e.target : null;
    const form = input?.closest("form[data-settings-effort]");
    if (!input || !form)
        return;
    const notice = document.getElementById("settings-effort-notice");
    let problem = "";
    try {
        const res = await fetch(form.action, { method: "POST", body: new URLSearchParams({ role: input.name, effort: input.value }) });
        if (!res.ok)
            problem = (await res.text()).trim() || `Not saved: ${res.statusText}`;
    }
    catch {
        problem = "Could not reach the app. The change was not saved.";
    }
    if (problem)
        form.reset();
    if (!notice)
        return;
    notice.textContent = problem;
    notice.hidden = problem === "";
});
startWallpaper(() => live?.hold());
// The minimap, a group of the session bar: the whole canvas in small, with its
// memos and links, and the part the view shows as a frame. Pressing it moves the
// view there; dragging moves it along, the frame where it was grabbed, anywhere
// else its middle. Meanwhile the rest of the bar is hidden (data-steering, see
// input.css), so that the memos behind it show.
//
// It is as wide as the bar, and as high as the canvas then needs, up to a limit,
// beyond which the canvas is squeezed. In a low window the bar makes it lower
// (see bar.html), and if that leaves too little, it goes.
//
// draw draws the memos and links, when the canvas changes, at most once a frame.
// fit gives the picture its size, which also changes with the window and the
// other groups of the bar, and follow moves the frame when the view scrolls.
(() => {
    const box = document.getElementById("minimap");
    const canvas = document.getElementById("canvas");
    const view = canvas?.closest("main");
    const bar = box?.parentElement;
    if (!box || !canvas || !view || !bar)
        return;
    const minH = 48; // of the picture, in pixels
    const maxH = 184;
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("aria-hidden", "true");
    svg.classList.add("block", "size-full", "bg-page", "cursor-pointer", "touch-none");
    svg.setAttribute("preserveAspectRatio", "none");
    box.append(svg);
    // How the minimap was fitted last: the size of a canvas pixel in it, across
    // and down, and the frame of the view, in pixels of the canvas, from its top
    // left corner.
    let scale = { x: 1, y: 1 };
    let frame = { x: 0, y: 0, w: 0, h: 0 };
    const el = (name, attrs, classes) => {
        const e = document.createElementNS(ns, name);
        for (const [k, v] of Object.entries(attrs))
            e.setAttribute(k, String(v));
        e.setAttribute("class", classes);
        e.setAttribute("vector-effect", "non-scaling-stroke");
        e.setAttribute("stroke-width", "1");
        return e;
    };
    const picture = document.createElementNS(ns, "g");
    const outline = el("rect", {}, "fill-emerald-500/10 stroke-emerald-600");
    svg.append(picture, outline);
    function fit() {
        box.hidden = !canvas.querySelector(":scope > [data-memo]");
        if (box.hidden)
            return;
        const z = zoom.level();
        // The canvas fills the view at least.
        const w = view.scrollWidth / z;
        const h = view.scrollHeight / z;
        const wanted = Math.max(minH, Math.min(maxH, Math.round((box.clientWidth * h) / w)));
        box.style.height = `${wanted + box.offsetHeight - box.clientHeight}px`; // with the border
        // What the bar leaves of it.
        const { clientWidth, clientHeight } = box;
        box.hidden = clientHeight < minH;
        if (box.hidden)
            return;
        scale = { x: clientWidth / w, y: clientHeight / h };
        const zero = originOf(canvas);
        svg.setAttribute("viewBox", `${-zero.x} ${-zero.y} ${w} ${h}`);
        svg.style.setProperty("--corner-x", `${2 / scale.x}px`); // input.css
        svg.style.setProperty("--corner-y", `${2 / scale.y}px`);
        follow();
    }
    function follow() {
        if (box.hidden)
            return;
        const z = zoom.level();
        frame = { x: view.scrollLeft / z, y: view.scrollTop / z, w: view.clientWidth / z, h: view.clientHeight / z };
        // Half a pixel further in, as its line would else be cut off at the edges.
        const inset = { x: 0.5 / scale.x, y: 0.5 / scale.y };
        const zero = originOf(canvas);
        outline.setAttribute("x", String(frame.x - zero.x + inset.x));
        outline.setAttribute("y", String(frame.y - zero.y + inset.y));
        outline.setAttribute("width", String(Math.max(0, frame.w - 2 * inset.x)));
        outline.setAttribute("height", String(Math.max(0, frame.h - 2 * inset.y)));
    }
    // update puts the parts in the picture. If it has the same elements as before,
    // as on every step of a drag, they only take over what changed: new elements
    // would make the browser check the :has() rules in input.css again, and with
    // them restyle the whole page.
    function update(parts) {
        const now = [...picture.children];
        if (now.length !== parts.length || parts.some((part, i) => part.tagName !== now[i].tagName)) {
            picture.replaceChildren(...parts);
            return;
        }
        parts.forEach((part, i) => {
            const at = now[i];
            for (const name of new Set([...at.getAttributeNames(), ...part.getAttributeNames()])) {
                const value = part.getAttribute(name);
                if (value === null)
                    at.removeAttribute(name);
                else if (at.getAttribute(name) !== value)
                    at.setAttribute(name, value);
            }
            const title = part.firstElementChild?.textContent ?? "";
            if (at.firstElementChild && at.firstElementChild.textContent !== title)
                at.firstElementChild.textContent = title;
        });
    }
    function draw() {
        drawing = 0;
        const parts = [];
        for (const path of canvas.querySelectorAll("path.link")) {
            parts.push(el("path", { d: path.getAttribute("d") ?? "" }, "fill-none stroke-stone-400"));
        }
        for (const memo of canvas.querySelectorAll(":scope > [data-memo]")) {
            const b = boxOf(canvas, memo);
            // The colours of the card's border (memo.html), where unread wins, and
            // pink for "have a look", which the card shows with a ribbon.
            const state = memo.hasAttribute("data-unread")
                ? "fill-surface stroke-violet-400"
                : memo.hasAttribute("data-look")
                    ? "fill-surface stroke-pink-500"
                    : memo.hasAttribute("data-working")
                        ? "fill-surface stroke-sky-300"
                        : "fill-surface stroke-stone-200 dark:stroke-stone-300";
            const dashes = memo.hasAttribute("data-empty-memo") ? { "stroke-dasharray": "3 2" } : {};
            const rect = el("rect", { x: b.x, y: b.y, width: b.w, height: b.h, ...dashes }, state);
            const title = document.createElementNS(ns, "title");
            title.textContent = links.titleOf(memo);
            rect.append(title);
            parts.push(rect);
        }
        for (const card of canvas.querySelectorAll("[data-memo-draft]")) {
            const b = boxOf(canvas, card);
            const attrs = { x: b.x, y: b.y, width: b.w, height: b.h, "stroke-dasharray": "3 2" };
            const rect = el("rect", attrs, "fill-none stroke-sky-300");
            const title = document.createElementNS(ns, "title");
            title.textContent = "New memo";
            rect.append(title);
            parts.push(rect);
        }
        update(parts);
        fit();
    }
    let drawing = 0;
    function schedule() {
        drawing ||= requestAnimationFrame(draw);
    }
    // Pressing and dragging: where in the frame it is held, in pixels of the
    // canvas, from the frame's middle, and where the pointer went down. It drags
    // once it is a few pixels from there, so that the bar doesn't blink on a click.
    let held;
    const slack = 3;
    const pointAt = (e) => {
        const at = svg.getBoundingClientRect();
        return { x: (e.clientX - at.left) / scale.x, y: (e.clientY - at.top) / scale.y };
    };
    function go(e) {
        if (!held)
            return;
        const p = pointAt(e);
        const z = zoom.level();
        view.scrollTo((p.x - held.dx - frame.w / 2) * z, (p.y - held.dy - frame.h / 2) * z);
    }
    svg.addEventListener("pointerdown", (e) => {
        if (held || !e.isPrimary || e.button !== 0)
            return;
        e.preventDefault(); // no text selection
        const p = pointAt(e);
        const inside = p.x >= frame.x && p.x <= frame.x + frame.w && p.y >= frame.y && p.y <= frame.y + frame.h;
        held = {
            pointer: e.pointerId,
            dx: inside ? p.x - (frame.x + frame.w / 2) : 0,
            dy: inside ? p.y - (frame.y + frame.h / 2) : 0,
            x: e.clientX,
            y: e.clientY,
        };
        svg.setPointerCapture(e.pointerId);
        svg.classList.add("cursor-grabbing");
        go(e);
    });
    svg.addEventListener("pointermove", (e) => {
        if (held?.pointer !== e.pointerId)
            return;
        if (Math.hypot(e.clientX - held.x, e.clientY - held.y) > slack)
            bar.toggleAttribute("data-steering", true);
        go(e);
    });
    svg.addEventListener("lostpointercapture", (e) => {
        if (held?.pointer !== e.pointerId)
            return;
        held = undefined;
        svg.classList.remove("cursor-grabbing");
        bar.removeAttribute("data-steering");
    });
    view.addEventListener("scroll", follow, { passive: true });
    // What changes the picture: zooming (on the view's style), memos that come,
    // go, move, grow or change their state, and links redrawn.
    // Not the memos' content, which changes with every key typed into them.
    const changes = new MutationObserver(schedule);
    changes.observe(view, { subtree: true, attributes: true, attributeFilter: ["style", "d", "data-unread", "data-look", "data-working"] });
    changes.observe(canvas, { childList: true });
    const grown = new ResizeObserver(schedule);
    // What changes its size: the window and the groups of the bar, other than the
    // agents, whose size follows from that of the minimap.
    const sizes = new ResizeObserver(fit);
    for (const el of [view, bar, ...bar.children])
        if (el !== box && el.id !== "agents")
            sizes.observe(el);
    const observe = () => {
        for (const memo of canvas.querySelectorAll(":scope > [data-memo]"))
            grown.observe(memo);
    };
    document.addEventListener("live:refreshed", () => {
        observe();
        schedule();
    });
    observe();
    schedule();
})();
// Copying a memo's ID, a link to it, or its content, with the menu in its
// header (data-copy-menu in memo.html). Content goes to the clipboard twice:
// as Markdown for apps that take plain text, and as HTML for those that take
// formatted text. With "images" the HTML has the images in it as data: URLs,
// so that they go along to apps that cannot reach this app; otherwise it
// refers to them by their URLs. The composers take in both (see composer.ts).
// Updates wait while a menu is open, as they would close it.
(() => {
    let release;
    const menuOf = (el) => el.querySelector("[role=menu]");
    const toggleOf = (el) => el.querySelector("[data-copy-toggle]");
    const current = () => [...document.querySelectorAll("[data-copy-menu]")].find((m) => !menuOf(m).hidden);
    // show opens a menu, or with null closes the open one.
    function show(wrap, focus = false) {
        const open = current();
        if (open && open !== wrap) {
            menuOf(open).hidden = true;
            toggleOf(open).setAttribute("aria-expanded", "false");
            release?.();
            release = undefined;
        }
        if (!wrap || wrap === open)
            return;
        menuOf(wrap).hidden = false;
        toggleOf(wrap).setAttribute("aria-expanded", "true");
        release = live?.hold();
        if (focus)
            wrap.querySelector("[role=menuitem]")?.focus();
    }
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const toggle = e.target.closest("[data-copy-toggle]");
        if (toggle) {
            const wrap = toggle.closest("[data-copy-menu]");
            // detail 0: by the keyboard, which then goes on into the menu.
            show(wrap === current() ? null : wrap, e.detail === 0);
            return;
        }
        const item = e.target.closest("[data-copy]");
        if (item)
            void copy(item);
        else if (!e.target.closest("[data-copy-menu] [role=menu]"))
            show(null);
    });
    // Escape closes the menu, before it would shrink a maximised memo; the arrow
    // keys go from item to item.
    window.addEventListener("keydown", (e) => {
        const wrap = current();
        if (!wrap || e.isComposing)
            return;
        if (e.key === "Escape") {
            const inside = wrap.contains(document.activeElement);
            show(null);
            if (inside)
                toggleOf(wrap).focus();
            e.stopPropagation();
            return;
        }
        if (e.key !== "ArrowDown" && e.key !== "ArrowUp")
            return;
        const items = [...wrap.querySelectorAll("[role=menuitem]")];
        const at = items.indexOf(document.activeElement);
        const down = e.key === "ArrowDown";
        const next = at < 0 ? (down ? 0 : items.length - 1) : (at + (down ? 1 : -1) + items.length) % items.length;
        items[next]?.focus();
        e.preventDefault();
    }, { capture: true });
    document.addEventListener("focusout", (e) => {
        const wrap = current();
        if (wrap && e.relatedTarget instanceof Node && !wrap.contains(e.relatedTarget))
            show(null);
    });
    async function copy(item) {
        const wrap = item.closest("[data-copy-menu]");
        const memo = item.closest("[data-memo]");
        const label = item.querySelector("[data-copy-label]");
        const text = label.textContent;
        try {
            switch (item.dataset.copy) {
                case "id":
                    await navigator.clipboard.writeText(memo.id);
                    break;
                case "link":
                    await navigator.clipboard.writeText(new URL("#" + memo.id, location.href).href);
                    break;
                default:
                    label.textContent = "Copying…";
                    await copyContent(memo, wrap.dataset.markdown, item.dataset.copy === "images");
            }
            label.textContent = "Copied ✓";
            await new Promise((resolve) => setTimeout(resolve, 700));
            if (current() === wrap) {
                show(null);
                if (wrap.contains(document.activeElement))
                    toggleOf(wrap).focus();
            }
        }
        catch (err) {
            console.error(err);
            label.textContent = "Could not copy";
            await new Promise((resolve) => setTimeout(resolve, 1500));
        }
        finally {
            label.textContent = text;
        }
    }
    // copyContent puts the memo's title and content on the clipboard. Both
    // formats are given as promises, which keeps the clipboard writable while
    // they are fetched: browsers allow writing only right after a click.
    async function copyContent(memo, markdownURL, embed) {
        const plain = fetch(markdownURL).then(async (res) => {
            if (!res.ok)
                throw new Error(`Markdown: ${res.status} ${res.statusText}`);
            return new Blob([await res.text()], { type: "text/plain" });
        });
        const html = (async () => {
            const doc = document.createElement("div");
            const title = document.createElement("h1");
            title.textContent = memo.querySelector("h2")?.textContent ?? "";
            const content = memo.querySelector("[data-content]").cloneNode(true);
            content.querySelector("[data-asked]")?.remove(); // not part of the content
            // Links to the memo's own chapters are of no use outside of it.
            for (const a of content.querySelectorAll("a[data-to-chapter]:not([data-jump])"))
                (a.closest(".memo-chip") ?? a).replaceWith(...a.childNodes);
            content.querySelector("[data-chapter-boxes]")?.remove();
            stripKeep(content);
            stripFolds(content); // all of it, also what is collapsed
            stripCopyButtons(content);
            stripFileLinks(content);
            stripTables(content);
            stripWide(content);
            stripSorting(content);
            stripDiagramButtons(content);
            doc.append(title, ...content.childNodes);
            // Full URLs, which hold wherever the text is pasted.
            for (const a of doc.querySelectorAll("a[href]"))
                a.setAttribute("href", a.href);
            for (const img of doc.querySelectorAll("img[src]")) {
                img.setAttribute("src", embed ? await dataURL(lightImage(img.src)) : lightImage(img.src));
                img.removeAttribute("srcset");
            }
            return new Blob([`<meta charset="utf-8">${doc.innerHTML}`], { type: "text/html" });
        })();
        await navigator.clipboard.write([new ClipboardItem({ "text/plain": plain, "text/html": html })]);
    }
    // dataURL returns the image at url as a data: URL.
    async function dataURL(url) {
        const res = await fetch(url);
        if (!res.ok)
            throw new Error(`${url}: ${res.status} ${res.statusText}`);
        const blob = await res.blob();
        return new Promise((resolve, reject) => {
            const reader = new FileReader();
            reader.onload = () => resolve(reader.result);
            reader.onerror = () => reject(reader.error);
            reader.readAsDataURL(blob);
        });
    }
})();
// The settings of CLI sessions: a command with a new key, to connect a
// directory. The key is shown only now, so an update of the page leaves it
// alone, and it goes once the user is done with it.
(() => {
    const connect = document.querySelector("[data-cli-connect]");
    const box = document.querySelector("[data-cli-new]");
    const start = document.querySelector("[data-cli-start]"); // holds the name and connect
    const name = start?.querySelector("input");
    const command = box?.querySelector("[data-cli-command]");
    const copy = box?.querySelector("[data-cli-copy]");
    const notice = document.querySelector("[data-cli-notice]");
    if (!connect || !start || !name || !box || !command || !copy || !notice)
        return;
    start.addEventListener("submit", async (e) => {
        e.preventDefault();
        connect.disabled = true;
        let problem = "";
        try {
            const res = await fetch(connect.dataset.cliConnect, { method: "POST", body: new URLSearchParams({ name: name.value }) });
            const text = (await res.text()).trim();
            if (res.ok)
                command.textContent = text;
            else
                problem = text || res.statusText;
        }
        catch {
            problem = "Could not reach the app.";
        }
        connect.disabled = false;
        notice.textContent = problem;
        notice.hidden = problem === "";
        if (problem)
            return;
        box.hidden = false;
        name.value = "";
        start.hidden = true;
        box.scrollIntoView({ block: "nearest" });
    });
    copy.addEventListener("click", async () => {
        try {
            await navigator.clipboard.writeText(command.textContent ?? "");
            copy.textContent = "Copied";
        }
        catch {
            getSelection()?.selectAllChildren(command); // to copy by hand
            copy.textContent = "Press Ctrl+C";
        }
        window.setTimeout(() => (copy.textContent = "Copy"), 2000);
    });
    box.querySelector("[data-cli-done]")?.addEventListener("click", () => {
        box.hidden = true;
        command.textContent = "";
        start.hidden = false;
        connect.focus();
    });
})();
