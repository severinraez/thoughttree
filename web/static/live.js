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
        const start = field?.selectionStart ?? null;
        const end = field?.selectionEnd ?? null;
        for (const el of document.querySelectorAll("[data-live]")) {
            const next = doc.getElementById(el.id);
            if (!next)
                continue;
            for (const input of el.querySelectorAll("[data-key]")) {
                const twin = next.querySelector(`[data-key="${CSS.escape(input.dataset.key ?? "")}"]`);
                if (twin)
                    twin.value = input.value;
            }
            for (const box of el.querySelectorAll("[data-scroll]")) {
                const twin = next.querySelector(`#${CSS.escape(box.id)}`);
                if (twin)
                    twin.dataset.scrollTop = String(box.scrollTop);
            }
            el.replaceWith(document.importNode(next, true));
        }
        for (const box of document.querySelectorAll("[data-scroll][data-scroll-top]")) {
            box.scrollTop = Number(box.dataset.scrollTop);
        }
        if (focusKey) {
            const input = document.querySelector(`[data-key="${CSS.escape(focusKey)}"]`);
            if (input) {
                input.focus({ preventScroll: true });
                input.setSelectionRange(start, end);
            }
        }
    }
})();
