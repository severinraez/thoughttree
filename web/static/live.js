"use strict";
// Live updates for an idea page: on each "change" event from the server,
// fetch the page again and swap the elements marked data-live, keeping what
// the user is typing and where they have scrolled.
(() => {
    const url = document.querySelector("[data-events]")?.dataset.events;
    if (!url)
        return;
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
    async function refresh() {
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
        const active = document.activeElement;
        const field = active instanceof HTMLInputElement || active instanceof HTMLTextAreaElement ? active : null;
        const focusKey = field?.dataset.key;
        const focusID = active?.id;
        const start = field?.selectionStart ?? null;
        const end = field?.selectionEnd ?? null;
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
