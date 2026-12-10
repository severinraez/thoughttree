"use strict";
// Live updates for an idea page: on each "change" event from the server,
// fetch the page again and swap the elements marked data-live, keeping what
// the user is typing and where they have scrolled.
//
// hold stops the swapping, so that the elements on the page stay, until the
// function it returns is called.
const live = (() => {
    const url = document.querySelector("[data-events]")?.dataset.events;
    if (!url)
        return undefined;
    let holds = 0;
    let latest = 0; // number of the last refresh; an older one is out of date
    let timer;
    const schedule = () => {
        clearTimeout(timer);
        timer = window.setTimeout(refresh, 200);
    };
    const events = new EventSource(url);
    events.addEventListener("change", schedule);
    let opened = false;
    events.addEventListener("open", () => {
        if (opened)
            schedule(); // reconnected: we may have missed changes
        opened = true;
    });
    function hold() {
        holds++;
        latest++; // drop a refresh that is under way
        return () => {
            holds--;
            schedule(); // we may have missed changes
        };
    }
    async function refresh() {
        if (holds > 0)
            return;
        const mine = ++latest;
        let doc;
        try {
            const res = await fetch(location.pathname, { headers: { Accept: "text/html" } });
            if (!res.ok)
                return;
            doc = new DOMParser().parseFromString(await res.text(), "text/html");
        }
        catch {
            return;
        }
        if (mine !== latest)
            return;
        const active = document.activeElement;
        const field = active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement ? active : null;
        const focusKey = field?.dataset.key;
        const focusID = active?.id;
        const start = field?.selectionStart ?? null;
        const end = field?.selectionEnd ?? null;
        // The server does not know which memo is maximised.
        for (const memo of document.querySelectorAll("[data-live] [data-maximised]")) {
            doc.getElementById(memo.id)?.toggleAttribute("data-maximised", true);
        }
        for (const el of document.querySelectorAll("[data-live]")) {
            const next = doc.getElementById(el.id);
            // Leave what has not changed alone, with its selection and animations.
            if (!next || el.isEqualNode(next))
                continue;
            for (const input of el.querySelectorAll("[data-key]")) {
                const twin = next.querySelector(`[data-key="${CSS.escape(input.dataset.key ?? "")}"]`);
                if (twin)
                    twin.value = input.value;
            }
            for (const box of el.querySelectorAll("[data-scroll]")) {
                const twin = next.querySelector(`#${CSS.escape(box.id)}`);
                if (twin) {
                    twin.dataset.scrollTop = String(box.scrollTop);
                    twin.dataset.scrollLeft = String(box.scrollLeft);
                }
            }
            const fresh = document.importNode(next, true);
            el.replaceWith(fresh);
            // Carry on with the animations instead of starting them again.
            for (const animation of fresh.getAnimations({ subtree: true }))
                animation.startTime = 0;
        }
        for (const box of document.querySelectorAll("[data-scroll][data-scroll-top]")) {
            box.scrollTop = Number(box.dataset.scrollTop);
            box.scrollLeft = Number(box.dataset.scrollLeft);
            delete box.dataset.scrollTop;
            delete box.dataset.scrollLeft;
        }
        if (focusKey) {
            const input = document.querySelector(`[data-key="${CSS.escape(focusKey)}"]`);
            if (input) {
                input.focus({ preventScroll: true });
                input.setSelectionRange(start, end);
            }
        }
        else if (focusID && document.activeElement === document.body) {
            document.getElementById(focusID)?.focus({ preventScroll: true });
        }
        document.dispatchEvent(new Event("live:refreshed"));
    }
    return { hold };
})();
// Forms with data-confirm ask before they are submitted.
document.addEventListener("submit", (e) => {
    const question = e.target instanceof HTMLElement ? e.target.dataset.confirm : undefined;
    if (question && !confirm(question))
        e.preventDefault();
});
// Writing to a memo or to the idea, with the forms marked data-send. The text is
// sent in the background: loading the page again would scroll the canvas, shrink
// a maximised memo and drop what is typed in other fields. The next refresh
// shows the input, and the memo scrolls to it.
(() => {
    // The memos that have yet to show an input, by ID, with the number of inputs
    // they have once they do.
    const awaited = new Map();
    const inputsOf = (id) => document.querySelectorAll(`#${CSS.escape(id)} [data-input]`);
    document.addEventListener("submit", async (e) => {
        const form = e.target;
        if (!live || !(form instanceof HTMLFormElement) || !form.matches("[data-send]"))
            return;
        const field = form.querySelector("[data-key]");
        if (!field)
            return;
        e.preventDefault();
        const text = field.value;
        const body = new FormData(form);
        const memo = form.closest("[data-move]")?.id; // none when writing to the idea
        field.value = ""; // right away, so that a second Enter does not send it again
        if (memo && text.trim()) {
            awaited.set(memo, Math.max(awaited.get(memo) ?? 0, inputsOf(memo).length) + 1);
        }
        try {
            // The server answers with a redirect to the page, which is not needed.
            const res = await fetch(form.action, { method: "POST", body, redirect: "manual" });
            if (res.type !== "opaqueredirect")
                throw new Error(await res.text());
        }
        catch (err) {
            if (memo) {
                const count = (awaited.get(memo) ?? 0) - 1;
                if (count > inputsOf(memo).length)
                    awaited.set(memo, count);
                else
                    awaited.delete(memo);
            }
            // Give the text back, before what was typed since. A refresh may have
            // replaced the field.
            const key = CSS.escape(field.dataset.key ?? "");
            const now = document.querySelector(`[data-key="${key}"]`);
            if (now)
                now.value = now.value ? `${text} ${now.value}` : text;
            alert(`Your text was not sent.\n\n${err instanceof Error ? err.message : err}`);
        }
    });
    document.addEventListener("live:refreshed", () => {
        for (const [memo, count] of awaited) {
            const inputs = inputsOf(memo);
            if (inputs.length < count)
                continue;
            awaited.delete(memo);
            const last = inputs[inputs.length - 1];
            if (last)
                reveal(last);
        }
    });
    // reveal scrolls the memo, as little as needed, until the input is in view:
    // all of it, or its start if it is too long. scrollIntoView would scroll the
    // canvas too. It does not glide, as the next refresh would cut that short.
    function reveal(input) {
        const box = input.closest("[data-scroll]");
        if (!box)
            return;
        const margin = 10;
        const view = box.getBoundingClientRect();
        const at = input.getBoundingClientRect();
        const scale = view.height / box.offsetHeight || 1; // the canvas may be zoomed
        const above = (at.top - view.top) / scale - margin;
        const below = (at.bottom - view.top) / scale + margin - box.clientHeight;
        if (above < 0)
            box.scrollTop += above;
        else if (below > 0)
            box.scrollTop += Math.min(above, below);
    }
})();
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
// dragged reports whether the last press on the page became a drag of a memo.
// The browser sends a click after one too.
let dragged = false;
// Dragging a memo by its header moves it, dragging the grip in its corner
// resizes it. The server stores the result when the memo is dropped; if that
// fails or the drag is cancelled, the next refresh puts the memo back.
(() => {
    const start = 4; // pixels the pointer moves before a press becomes a drag
    const edge = 48; // dragging this close to the edge of the view scrolls it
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
    // move puts the memo, or its corner, under the pointer. Its place on the
    // canvas also changes when the canvas scrolls below a pointer at rest.
    function move(d) {
        const origin = d.canvas.getBoundingClientRect();
        const padding = Number(d.canvas.dataset.padding);
        const x = Math.round((d.x - origin.left) / zoom.level() - d.grabX);
        const y = Math.round((d.y - origin.top) / zoom.level() - d.grabY);
        if (d.resize) {
            const width = Math.max(Number(d.canvas.dataset.minW), x - prop(d.memo, "--x"));
            const height = Math.max(Number(d.canvas.dataset.minH), y - prop(d.memo, "--y"));
            d.memo.style.setProperty("--w", String(width));
            d.memo.style.setProperty("--h", String(height));
        }
        else {
            d.memo.style.setProperty("--x", String(Math.max(padding, x)));
            d.memo.style.setProperty("--y", String(Math.max(padding, y)));
        }
        // Make room; the server sets the final size.
        const right = prop(d.memo, "--x") + widthOf(d.memo);
        const bottom = prop(d.memo, "--y") + heightOf(d.canvas, d.memo);
        const w = Math.max(prop(d.canvas, "--canvas-w"), right + 2 * padding);
        const h = Math.max(prop(d.canvas, "--canvas-h"), bottom + 2 * padding);
        d.canvas.style.setProperty("--canvas-w", `${w}px`);
        d.canvas.style.setProperty("--canvas-h", `${h}px`);
        const id = CSS.escape(d.memo.id);
        for (const path of d.canvas.querySelectorAll(`path[data-from="${id}"], path[data-to="${id}"]`)) {
            const from = document.getElementById(path.getAttribute("data-from") ?? "");
            const to = document.getElementById(path.getAttribute("data-to") ?? "");
            if (from && to)
                path.setAttribute("d", connect(d.canvas, from, to));
        }
    }
    // connect returns the path of a link, like connect in view.go.
    function connect(canvas, from, to) {
        const linkY = Number(canvas.dataset.linkY);
        const end = (m) => ({ x: prop(m, "--x"), y: prop(m, "--y") + linkY, w: widthOf(m) });
        let a = end(from);
        let b = end(to);
        if (b.x < a.x || (b.x === a.x && b.y < a.y))
            [a, b] = [b, a];
        const x1 = a.x + a.w;
        let x2 = b.x;
        let c = (x1 + x2) / 2;
        if (x2 < x1) {
            x2 += b.w;
            c = Math.max(x1, x2) + 60;
        }
        return `M ${x1} ${a.y} C ${c} ${a.y}, ${c} ${b.y}, ${x2} ${b.y}`;
    }
    // scroll runs on every frame of a drag and scrolls while the pointer is
    // near an edge of the view, the faster the closer it is.
    function scroll() {
        if (!drag)
            return;
        const box = drag.view.getBoundingClientRect();
        const near = (distance) => Math.max(0, edge - Math.max(0, distance));
        const speed = (p, lo, hi) => Math.trunc((near(hi - p) - near(p - lo)) / 3);
        let dx = speed(drag.x, box.left, box.right);
        let dy = speed(drag.y, box.top, box.bottom);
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
// Maximising a memo with the button in its header, until the button or Escape
// shrinks it again. The state is the memo's data-maximised; input.css does the
// rest.
(() => {
    const maximised = () => document.querySelector("[data-maximised]");
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        const memo = e.target.closest("[data-maximise]")?.closest("[data-move]");
        if (memo) {
            memo.toggleAttribute("data-maximised");
            return;
        }
        // A link to another memo, which is behind this one: maximise that one instead, and
        // have the canvas show it once it is shrunk.
        const open = maximised();
        const link = e.target.closest('a[href^="#"]');
        if (!open || !link || e.ctrlKey || e.metaKey || e.shiftKey)
            return;
        const next = document.getElementById(link.hash.slice(1));
        if (!next?.matches("[data-move]") || next === open)
            return;
        open.toggleAttribute("data-maximised", false);
        next.scrollIntoView();
        next.toggleAttribute("data-maximised", true);
    });
    document.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || e.isComposing)
            return;
        // Escape closes an open transcript first. Its listener runs after this one.
        if (document.getElementById("session-tip")?.hidden === false)
            return;
        maximised()?.toggleAttribute("data-maximised", false);
    });
})();
// The session bar: pointing at an agent's circle opens a tooltip above it that
// streams the agent's transcript. A click pins the tooltip. The circles are
// replaced when the page updates, so the listeners are on the document and a
// circle is remembered by its ID.
(() => {
    const tip = document.getElementById("session-tip");
    const head = tip?.querySelector("[data-tip-head]");
    const body = tip?.querySelector("[data-tip-body]");
    const entries = tip?.querySelector("[data-tip-entries]");
    const partial = tip?.querySelector("[data-tip-partial]");
    const none = tip?.querySelector("[data-tip-none]");
    if (!tip || !head || !body || !entries || !partial || !none)
        return;
    let shown = ""; // ID of the circle whose transcript is shown
    let pinned = false;
    let stream;
    let hiding;
    const circleAt = (target) => target instanceof Element ? target.closest("[data-session]") : null;
    const inTip = (target) => target instanceof Node && tip.contains(target);
    function show(circle) {
        clearTimeout(hiding);
        hiding = undefined;
        if (shown === circle.id)
            return;
        hide();
        shown = circle.id;
        stream = new EventSource(circle.dataset.session ?? "");
        stream.addEventListener("head", (e) => {
            head.innerHTML = e.data;
            tip.hidden = false;
            place();
        });
        stream.addEventListener("entries", (e) => update(() => append(e.data)));
        stream.addEventListener("partial", (e) => update(() => (partial.innerHTML = e.data)));
    }
    function hide() {
        clearTimeout(hiding);
        hiding = undefined;
        stream?.close();
        stream = undefined;
        shown = "";
        pin(false);
        tip.hidden = true;
        for (const el of [head, entries, partial])
            el.replaceChildren();
        none.hidden = true;
    }
    function pin(on) {
        pinned = on;
        tip.toggleAttribute("data-pinned", on);
    }
    // place puts the tooltip above its circle, inside the window.
    function place() {
        const circle = document.getElementById(shown);
        if (!circle || tip.hidden)
            return;
        const at = circle.getBoundingClientRect();
        const left = at.left + at.width / 2 - tip.offsetWidth / 2;
        tip.style.left = `${Math.max(8, Math.min(left, window.innerWidth - tip.offsetWidth - 8))}px`;
        tip.style.bottom = `${window.innerHeight - at.top + 10}px`;
    }
    // update changes the transcript and keeps its end in view, unless the user
    // has scrolled up.
    function update(change) {
        const atEnd = body.scrollHeight - body.scrollTop - body.clientHeight < 30;
        change();
        none.hidden = entries.childElementCount > 0 || partial.childElementCount > 0;
        if (atEnd)
            body.scrollTop = body.scrollHeight;
    }
    // append adds entries and puts results below their calls, which may have
    // been made in parallel.
    function append(html) {
        entries.insertAdjacentHTML("beforeend", html);
        for (const result of entries.querySelectorAll(":scope > [data-result]")) {
            const id = CSS.escape(result.dataset.result ?? "");
            entries.querySelector(`:scope > [data-call="${id}"]`)?.append(result);
        }
    }
    document.addEventListener("pointerover", (e) => {
        if (pinned || e.pointerType === "touch")
            return; // a tap is a click
        const circle = circleAt(e.target);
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
        if (!pinned && shown)
            hiding ??= window.setTimeout(hide, 250);
    });
    document.addEventListener("click", (e) => {
        const circle = circleAt(e.target);
        if (circle) {
            const unpin = pinned && shown === circle.id;
            show(circle);
            pin(!unpin);
        }
        else if (inTip(e.target)) {
            pin(true); // reading, for example opening a result
        }
        else if (shown) {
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
        if (e.key === "Escape" && shown)
            hide();
    });
    window.addEventListener("resize", place);
    document.addEventListener("live:refreshed", place);
})();
