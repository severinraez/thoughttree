// The runner selects under the composers (select[data-runner]): the runner
// the user chooses for one message. The dot before a select shows the chosen
// runner's colour, from the option's data-dot, and the note (data-runner-note)
// what the preset is; it is hidden while another runner is chosen.
//
// The rows are live, so that a change of the idea's runners reaches them, and
// a live update replaces a row whose dot shows another runner than the
// preset. The choice is kept here and put back afterwards.
const chosen = new Map(); // select's id → the runner chosen
// show makes the dot and the note follow the select's value.
function show(select) {
    const row = select.closest("[data-runner-row]");
    const option = select.selectedOptions[0];
    const dot = row?.querySelector("[data-runner-dot]");
    if (dot) {
        for (const o of select.options)
            if (o.dataset.dot)
                dot.classList.remove(o.dataset.dot);
        if (option?.dataset.dot)
            dot.classList.add(option.dataset.dot);
    }
    const note = row?.querySelector("[data-runner-note]");
    if (note)
        note.hidden = !option?.defaultSelected;
}
// resetRunner sets a select back to its preset once its message is sent.
export function resetRunner(select) {
    for (const o of select.options)
        o.selected = o.defaultSelected;
    chosen.delete(select.id);
    show(select);
}
function isRunner(el) {
    return el instanceof HTMLSelectElement && el.hasAttribute("data-runner");
}
document.addEventListener("change", (e) => {
    if (!isRunner(e.target))
        return;
    const select = e.target;
    if (select.selectedOptions[0]?.defaultSelected)
        chosen.delete(select.id);
    else
        chosen.set(select.id, select.value);
    show(select);
});
// After a live update: put the choices back, if the idea still allows them.
document.addEventListener("live:refreshed", () => {
    for (const [id, runner] of chosen) {
        const select = document.getElementById(id);
        if (!isRunner(select)) {
            chosen.delete(id);
            continue;
        }
        if (![...select.options].some((o) => o.value === runner)) {
            chosen.delete(id);
            continue;
        }
        select.value = runner;
        show(select);
    }
});
