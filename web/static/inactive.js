// The inactive agents in the session bar (agent-group in bar.html). A circle in
// each group only counts them; while the group is open (data-open), they show
// instead. Pointing at a group opens it, and so does a press on the circle.
//
// The groups below move down for that. So a group stays open until the pointer
// leaves all agents: if it closed on the way to the next one, that one would move
// away from under the pointer.
//
// Updates replace the groups, so live.ts calls prepareInactive on the fetched
// page too: an open group does not differ then.
const agents = document.getElementById("agents");
const open = new Set(); // the runners of the open groups
let inside = false; // the pointer is over the agents
let held = false; // the transcript of an inactive agent is open
let keyboard = false; // the group was opened with the keyboard
let opening;
let closing;
const groupOf = (target) => (target instanceof Element ? target.closest("[data-agents-of]") : null);
const inList = (target) => target instanceof Element && target.closest("[data-inactive]") !== null;
const inTip = (target) => target instanceof Element && target.closest("#session-tip") !== null;
// prepareInactive marks the open groups in root.
export function prepareInactive(root) {
    for (const group of root.querySelectorAll("[data-agents-of]")) {
        group.toggleAttribute("data-open", open.has(group.dataset.agentsOf));
    }
}
function show(group) {
    open.add(group.dataset.agentsOf);
    prepareInactive(document);
}
function close() {
    stay();
    clearTimeout(opening);
    keyboard = false;
    open.clear();
    prepareInactive(document);
}
// closeSoon leaves time to come back, or to go on to a transcript.
function closeSoon() {
    if (!held && !keyboard && open.size > 0)
        closing ??= window.setTimeout(close, 300);
}
function stay() {
    clearTimeout(closing);
    closing = undefined;
}
if (agents) {
    document.addEventListener("pointerover", (e) => {
        if (e.pointerType === "touch")
            return; // a tap is a click
        clearTimeout(opening);
        inside = agents.contains(e.target);
        if (!inside)
            return closeSoon();
        stay();
        // Not while the pointer only passes, for example on its way to "Prune idle".
        const runner = groupOf(e.target)?.dataset.agentsOf;
        if (runner === undefined || open.has(runner))
            return;
        opening = window.setTimeout(() => {
            open.add(runner);
            prepareInactive(document);
        }, 100);
    });
    document.documentElement.addEventListener("pointerleave", (e) => {
        if (e.pointerType === "touch")
            return; // the finger is lifted
        clearTimeout(opening);
        inside = false;
        closeSoon();
    });
    document.addEventListener("click", (e) => {
        if (!(e.target instanceof Element))
            return;
        if (e.target.closest("[data-show-inactive]")) {
            const group = groupOf(e.target);
            show(group);
            if (e.detail > 0)
                return;
            keyboard = true;
            group.querySelector("[data-inactive] button")?.focus();
        }
        else if (!agents.contains(e.target) && !inTip(e.target) && !e.target.closest("[data-open-session]")) {
            close();
        }
    });
    // Opened with the keyboard, a group closes once the focus leaves the inactive
    // agents, or with Escape, which closes an open transcript first (live.ts).
    document.addEventListener("focusin", (e) => {
        if (keyboard && !inList(e.target) && !inTip(e.target))
            close();
    });
    window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape" || !keyboard || held || !inList(document.activeElement))
            return;
        e.stopImmediatePropagation(); // the session bar stays open (slide.ts)
        const group = groupOf(document.activeElement);
        close();
        group.querySelector("[data-show-inactive]")?.focus();
    }, { capture: true });
    // While an inactive agent's transcript is open, its circle stays in view. It
    // may have been opened from elsewhere, such as the updates.
    document.addEventListener("session:shown", (e) => {
        const circle = document.getElementById(e.detail);
        held = inList(circle);
        if (!held) {
            if (!inside)
                closeSoon();
            return;
        }
        stay(); // another transcript was open before
        const group = groupOf(circle);
        if (open.has(group.dataset.agentsOf))
            return;
        show(group);
        circle.scrollIntoView({ block: "nearest" });
    });
}
