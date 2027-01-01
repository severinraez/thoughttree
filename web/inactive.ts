// The inactive agents in the session bar: pointing at a section of the running
// agents shows the section's other agents below them. Until then, a circle in
// the section only counts them.
//
// The sections below move down for that. So a section stays open until the
// pointer leaves the whole group of the agents: if it closed on the way to the
// next one, that would move away from under the pointer.
//
// An update replaces the sections, so what shows goes by a style sheet instead
// of by attributes, which would be lost for a moment each time.

const agents = document.getElementById("agents");

if (agents) {
  const sheet = new CSSStyleSheet();
  document.adoptedStyleSheets.push(sheet);

  // Sections are known by their runner, which is "" if there is only host.
  const open = new Set<string>();
  let inside = false; // the pointer is in the group of the agents
  let held = false; // the transcript of an inactive agent is open
  let keyboard = false; // a section was opened with the keyboard
  let opening: number | undefined;
  let closing: number | undefined;

  const listOf = (runner: string) => agents.querySelector(`[data-inactive-of="${CSS.escape(runner)}"]`);
  const sectionAt = (target: Element | null) => target?.closest<HTMLElement>("[data-agents-of]")?.dataset.agentsOf;
  const inTip = (target: Element) => target.closest("#session-tip") !== null;

  function render(): void {
    const rules = [...open].map((runner) => {
      const name = `"${CSS.escape(runner)}"`;
      return `
        [data-agents-of=${name}] :is([data-inactive-preview], [data-preview-alone]) { display: none; }
        [data-inactive-of=${name}] { display: flex; }`;
    });
    sheet.replaceSync(rules.join(""));
  }
  function show(runner: string): void {
    if (open.has(runner)) return;
    open.add(runner);
    render();
  }
  function close(): void {
    clearTimeout(opening);
    clearTimeout(closing);
    closing = undefined;
    keyboard = false;
    if (open.size === 0) return;
    open.clear();
    render();
  }
  // closeSoon leaves time to come back, or to go on to a transcript.
  function closeSoon(): void {
    if (!held && !keyboard && open.size > 0) closing ??= window.setTimeout(close, 300);
  }

  document.addEventListener("pointerover", (e) => {
    if (e.pointerType === "touch" || !(e.target instanceof Element)) return; // a tap is a click
    clearTimeout(opening);
    inside = agents.contains(e.target);
    if (!inside) return closeSoon();
    clearTimeout(closing);
    closing = undefined;
    // Not while the pointer only passes, for example on its way to "Prune idle".
    const runner = sectionAt(e.target);
    if (runner !== undefined && !open.has(runner)) opening = window.setTimeout(() => show(runner), 100);
  });
  document.documentElement.addEventListener("pointerleave", (e) => {
    if (e.pointerType === "touch") return; // the finger is lifted
    clearTimeout(opening);
    inside = false;
    closeSoon();
  });

  document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element)) return;
    const preview = e.target.closest("[data-inactive-preview]");
    if (preview) {
      const runner = sectionAt(preview)!;
      show(runner);
      if (e.detail === 0) {
        keyboard = true;
        listOf(runner)?.querySelector("button")?.focus();
      }
    } else if (!agents.contains(e.target) && !inTip(e.target) && !e.target.closest("[data-open-session]")) {
      close();
    }
  });
  document.addEventListener("focusin", (e) => {
    if (keyboard && e.target instanceof Element && !e.target.closest("[data-inactive-of]") && !inTip(e.target)) close();
  });
  // Escape closes an open transcript first (live.ts).
  window.addEventListener(
    "keydown",
    (e) => {
      const runner = document.activeElement?.closest<HTMLElement>("[data-inactive-of]")?.dataset.inactiveOf;
      if (e.key !== "Escape" || !keyboard || held || runner === undefined) return;
      close();
      agents.querySelector<HTMLElement>(`[data-agents-of="${CSS.escape(runner)}"] [data-inactive-preview]`)?.focus();
    },
    { capture: true },
  );

  // While an inactive agent's transcript is open, its circle stays in view. It
  // may have been opened from elsewhere, such as the updates.
  document.addEventListener("session:shown", (e) => {
    const circle = document.getElementById((e as CustomEvent<string>).detail);
    const runner = circle?.closest<HTMLElement>("[data-inactive-of]")?.dataset.inactiveOf;
    held = runner !== undefined;
    if (runner === undefined) {
      if (!inside) closeSoon();
      return;
    }
    clearTimeout(closing); // another transcript was open before
    closing = undefined;
    if (!open.has(runner)) {
      show(runner);
      circle!.scrollIntoView({ block: "nearest" });
    }
  });
}
