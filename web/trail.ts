// The trail: the memos and chapters that the user followed links through, as
// chips in a group of the session bar (#trail in sessions.html), and the
// browser's history that goes with it.
//
// A trail is a list of stops, one for each memo that a link led to, with the
// chapters jumped between in it. Each stop is an entry in the browser's
// history, so that Back goes from memo to memo; jumps within a memo are only in
// the trail. The trail ends when the user goes somewhere without a link: clicks
// in another memo or shrinks a maximised one. Going back to an entry shows its
// trail again. The group only shows while there is a trail, unless the setting
// hides it.
//
// An entry of the history only holds its number. What belongs to it is in the
// session storage of the tab, as a page can't change entries it has left.

// View is what the window showed.
export interface View {
  x: number; // of the canvas's position 0
  y: number; // of the canvas's position 0, from the top of the window, as what is above the canvas may come and go
  zoom: number;
  maximised?: string; // the memo's ID
  top: number; // how far the memo's text was scrolled
  left: number;
}

interface Place {
  chapter?: string; // its slug; none for the memo as a whole
  name?: string;
  jumped?: boolean; // the first of a stop: a link led to the chapter, not to the memo
  view?: View; // when the user left it
}

interface Stop {
  memo: string;
  title: string;
  places: Place[];
  at: number; // the place that the user is at, or was last
}

// Entry belongs to an entry of the history: a stop of a trail, or just a view
// that the user left with a link that is in no memo.
interface Entry {
  trail?: string;
  stop: number;
  ended?: boolean;
  view?: View;
}

interface Store {
  last: number; // the last number given to a trail or a run
  entries: Record<string, Entry>; // by run and number
  trails: Record<string, Stop[]>;
}

export interface Page {
  zoom: () => number;
  // origin returns how far the canvas reaches left (x) and up (y) beyond position 0.
  origin: () => { x: number; y: number };
  // dragged reports whether the last press moved a memo instead of clicking it.
  dragged: () => boolean;
  // visit goes to the memo, or the chapter of it, like a link.
  visit: (memo: HTMLElement, chapter?: string) => void;
  // restore shows the view again and marks the memo or its chapter.
  restore: (view: View, memo?: HTMLElement, chapter?: string) => void;
}

export interface Trail {
  // follow notes that the user follows the link to the memo or its chapter, and calls go to go there.
  follow: (link: HTMLElement, memo: HTMLElement, chapter: string | undefined, go: () => void) => void;
  // end ends the trail: the user went somewhere without a link.
  end: () => void;
}

export function startTrail(page: Page): Trail {
  const line = document.getElementById("trail");
  const main = document.querySelector<HTMLElement>("main");
  const canvas = document.getElementById("canvas");
  if (!line || !main || !canvas) return { follow: (_link, _memo, _chapter, go) => go(), end: () => {} };

  const memoOf = (id: string) => {
    const memo = document.getElementById(id);
    return memo?.matches("[data-memo]") ? memo : undefined;
  };
  const maximised = () => canvas.querySelector<HTMLElement>("[data-maximised]")?.id;

  // What is stored, for the tab and the idea.
  const key = `trail:${location.pathname}`;
  let store: Store = { last: 0, entries: {}, trails: {} };
  try {
    store = (JSON.parse(sessionStorage.getItem(key) ?? "null") as Store | null) ?? store;
  } catch {
    // Storage is off: the trail lasts until the page is left.
  }
  function save(): void {
    try {
      sessionStorage.setItem(key, JSON.stringify(store));
    } catch {
      // Off or full.
    }
  }

  // The entry of the history that the page is at. Entries made one after the
  // other without leaving the page form a run, numbered without gaps, so the
  // difference of two numbers is how far apart they are.
  let run = 0;
  let number = 0;
  let address = location.href;
  const id = (n = number) => `${run}.${n}`;
  const entry = (): Entry => (store.entries[id()] ??= { stop: 0 });
  const stamp = (url?: string) => {
    history.replaceState({ trail: { run, number } }, "", url);
    address = location.href;
  };
  // forget drops the entries after this one, as the browser does when there is a new one.
  function forget(): void {
    for (let n = number + 1; store.entries[id(n)]; n++) delete store.entries[id(n)];
    const used = new Set(Object.values(store.entries).map((e) => e.trail));
    for (const trail of Object.keys(store.trails)) if (!used.has(trail)) delete store.trails[trail];
  }
  function push(next: Entry, url: string): void {
    number++;
    store.entries[id()] = next;
    forget();
    history.pushState({ trail: { run, number } }, "", url);
    address = location.href;
  }

  const stopsOf = (e: Entry): Stop[] | undefined => (e.trail && !e.ended ? store.trails[e.trail] : undefined);
  const placeOf = (stop: Stop) => stop.places[stop.at]!;
  const addressOf = (memo: string, chapter?: string) => `#${memo}${chapter ? `/${encodeURIComponent(chapter)}` : ""}`;
  const titleOf = (memo: HTMLElement) => memo.querySelector("h2")?.textContent?.trim() || memo.id;
  const newStop = (memo: HTMLElement, place: Place): Stop => ({ memo: memo.id, title: titleOf(memo), places: [place], at: 0 });
  function newTrail(stops: Stop[]): string {
    const trail = String(++store.last);
    store.trails[trail] = stops;
    return trail;
  }
  function placeIn(memo: HTMLElement, chapter?: string): Place {
    const heading = chapter && memo.querySelector(`[data-content] [data-chapter="${CSS.escape(chapter)}"]`);
    return heading ? { chapter, name: heading.textContent?.trim() || chapter } : {};
  }
  // chapterAround returns the slug of the chapter of the memo's text that the link is in.
  function chapterAround(link: HTMLElement): string | undefined {
    let chapter: string | undefined;
    for (const heading of link.closest("[data-content]")?.querySelectorAll<HTMLElement>("[data-chapter]") ?? []) {
      if (heading.contains(link) || heading.compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING) {
        chapter = heading.dataset.chapter;
      }
    }
    return chapter;
  }

  function viewOf(memo?: HTMLElement): View {
    const content = memo?.querySelector<HTMLElement>("[data-content]");
    const body = content?.parentElement?.closest<HTMLElement>("[data-scroll]");
    return {
      x: main!.scrollLeft - page.origin().x * page.zoom(),
      y: main!.scrollTop - page.origin().y * page.zoom() - main!.getBoundingClientRect().top,
      zoom: page.zoom(),
      maximised: maximised(),
      top: body?.scrollTop ?? 0,
      left: content?.scrollLeft ?? 0,
    };
  }
  // leave notes the view in the entry, to come back to.
  function leave(): void {
    const e = entry();
    const stop = stopsOf(e)?.[e.stop];
    if (stop) placeOf(stop).view = viewOf(memoOf(stop.memo));
    else if (!e.ended) e.view = viewOf();
  }
  // arrive shows what belongs to the entry.
  function arrive(): void {
    const e = entry();
    const stop = stopsOf(e)?.[e.stop];
    render();
    if (stop) {
      const { view, chapter } = placeOf(stop);
      const memo = memoOf(stop.memo);
      // Another place of the memo may have been chosen since. The page's first
      // entry stays without an address.
      if (location.hash) stamp(addressOf(stop.memo, chapter));
      if (view) page.restore(view, memo, chapter);
      else if (memo) page.visit(memo, chapter);
    } else if (e.view) {
      page.restore(e.view);
    }
    settle();
  }

  // Shrinking a maximised memo ends the trail, unless the trail itself did it.
  let was = maximised();
  const settle = () => (was = maximised());
  new MutationObserver(() => {
    const shrunk = was && !maximised();
    settle();
    if (shrunk) end();
  }).observe(canvas, { subtree: true, attributeFilter: ["data-maximised"] });

  function end(): void {
    const e = entry();
    if (!stopsOf(e)) return;
    e.ended = true;
    save();
    render();
  }

  function follow(link: HTMLElement, memo: HTMLElement, chapter: string | undefined, go: () => void): void {
    const from = link.closest<HTMLElement>("[data-memo]");
    const target = placeIn(memo, chapter);
    if (target.chapter) target.jumped = true;
    if (from) {
      let e = entry();
      let stops = stopsOf(e);
      if (stops?.[e.stop]?.memo !== from.id) {
        stops = [newStop(from, {})];
        e = store.entries[id()] = { trail: newTrail(stops), stop: 0 };
      }
      stops!.length = e.stop + 1;
      const stop = stops![e.stop]!;
      // The place left is where the link is, wherever the user came in.
      const place = { ...placeIn(from, chapterAround(link)), view: viewOf(from) };
      if (stop.at > 0 && stop.places[stop.at - 1]!.chapter === place.chapter) stop.at--;
      const { jumped } = placeOf(stop);
      stop.places.splice(stop.at, Infinity, { ...place, jumped });
      if (memo !== from) {
        stops!.push(newStop(memo, target));
        push({ trail: e.trail, stop: e.stop + 1 }, addressOf(memo.id, target.chapter));
      } else {
        if (target.chapter !== place.chapter) stop.at = stop.places.push(target) - 1;
        stamp(addressOf(memo.id, target.chapter));
      }
    } else {
      if (entry().ended) store.entries[id()] = { stop: 0 };
      leave();
      push({ trail: newTrail([newStop(memo, target)]), stop: 0 }, addressOf(memo.id, target.chapter));
    }
    save();
    render();
    go();
    settle();
  }

  // goTo goes to a place in the trail.
  function goTo(to: number, at?: number): void {
    const e = entry();
    const stop = stopsOf(e)?.[to];
    if (!stop) return;
    leave();
    if (at !== undefined) stop.at = at;
    save();
    const there = Object.keys(store.entries).find((k) => {
      const other = store.entries[k]!;
      return k.startsWith(`${run}.`) && other.trail === e.trail && other.stop === to;
    });
    const { chapter } = placeOf(stop);
    if (to === e.stop) {
      stamp(addressOf(stop.memo, chapter));
    } else if (there) {
      history.go(Number(there.split(".")[1]) - number); // popstate does the rest
      return;
    } else {
      push({ trail: e.trail, stop: to }, addressOf(stop.memo, chapter));
      save();
    }
    arrive();
  }

  // Back and forward, and a new address typed or pasted into the open page.
  window.addEventListener("popstate", (e) => {
    leave();
    const state = (e.state as { trail?: { run: number; number: number } } | null)?.trail;
    if (state) {
      ({ run, number } = state);
      address = location.href;
      entry().ended = false;
      arrive();
    } else {
      if (location.href !== address) number++; // else the browser replaced the entry
      store.entries[id()] = { stop: 0 };
      forget();
      stamp();
      render();
      visitAddress();
    }
    save();
  });
  window.addEventListener("pagehide", () => {
    leave();
    save();
  });

  function visitAddress(): void {
    const [, memoID, slug] = /^#([0-9a-f]{8})(?:\/(.+))?$/.exec(location.hash) ?? [];
    const memo = memoID && memoOf(memoID);
    if (!memo) return;
    let chapter = slug;
    try {
      chapter = slug && decodeURIComponent(slug);
    } catch {
      // Not encoded well: as it is.
    }
    page.visit(memo, chapter);
    settle();
  }

  // A click in another memo than the one the trail is at ends it. This listener
  // is added before those that follow links: a link there starts a new trail.
  document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element) || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || page.dragged()) return;
    const memo = e.target.closest("[data-memo]");
    const at = entry();
    const stop = stopsOf(at)?.[at.stop];
    if (!memo || !stop || memo.id === stop.memo) return;
    leave();
    end();
  });

  // The setting, kept in the browser for all ideas.
  const setting = "trail"; // "off", or none
  let on = true;
  function read(): void {
    try {
      on = localStorage.getItem(setting) !== "off";
    } catch {
      // Storage is off.
    }
    for (const box of document.querySelectorAll<HTMLInputElement>("[data-trail-option]")) box.checked = on;
  }
  document.addEventListener("change", (e) => {
    if (!(e.target instanceof HTMLInputElement) || !e.target.matches("[data-trail-option]")) return;
    on = e.target.checked;
    try {
      if (on) localStorage.removeItem(setting);
      else localStorage.setItem(setting, "off");
    } catch {
      // Storage is off or full: the trail stays as it was.
    }
    read();
    render();
  });
  window.addEventListener("storage", (e) => {
    if (e.key !== setting && e.key !== null) return;
    read();
    render();
  });

  // The chips: one for each memo, and those of the chapters that links led to.
  // chip returns a chip like memoChip's (memoref.go), but with a button that goes
  // to the stop (data-stop), or to one of its places (data-place).
  function chip(text: string, title: string, disabled: boolean, stop: number, place?: number): HTMLElement {
    const around = document.createElement("span");
    around.className = "memo-chip";
    const open = document.createElement("button");
    open.type = "button";
    open.className = "memo-ref";
    open.textContent = text;
    open.title = title;
    open.disabled = disabled;
    open.dataset.stop = String(stop);
    if (place !== undefined) open.dataset.place = String(place);
    around.append(open);
    return around;
  }

  let drawn = "";
  function render(): void {
    const e = entry();
    const stops = on ? (stopsOf(e) ?? []) : [];
    const list = document.createElement("ol");
    stops.forEach((stop, i) => {
      const memo = memoOf(stop.memo);
      if (memo) stop.title = titleOf(memo);
      const here = i === e.stop;
      const item = document.createElement("li");
      item.toggleAttribute("data-at", here);
      // The memo's chip stands for the first place too, unless a link led to a
      // chapter there. It goes there once the user is at the stop, and else to
      // where they left it.
      const whole = !stop.places[0]?.jumped;
      const main = chip(stop.title, `${stop.title} (${stop.memo}${memo ? "" : ", archived"})`, !memo, i, here && whole ? 0 : undefined);
      main.classList.toggle("memo-chip-agent", !!memo?.matches("[data-agent-memo]"));
      main.firstElementChild!.classList.toggle("memo-ref-archived", !memo);
      main.toggleAttribute("data-here", here);
      main.toggleAttribute("data-later", i > e.stop);
      if (here && whole && stop.at === 0) main.firstElementChild!.setAttribute("aria-current", "location");
      const copy = document.createElement("button");
      copy.type = "button";
      copy.className = "memo-copy";
      copy.title = "Copy the memo's ID";
      copy.dataset.copyMemo = stop.memo;
      main.append(copy);
      const row = document.createElement("div");
      row.className = "trail-memo";
      row.append(main);
      item.append(row);

      const chapters = document.createElement("div");
      chapters.className = "trail-chapters";
      stop.places.forEach((place, p) => {
        if (p === 0 && whole) return;
        const name = place.name ?? "Start";
        const sub = chip(name, name, !memo, i, p);
        sub.dataset.chipMemo = stop.memo; // it has no button with the ID; see chapter.ts
        if (place.chapter) (sub.firstElementChild as HTMLElement).dataset.toChapter = place.chapter;
        sub.firstElementChild!.classList.add("memo-ref-chapter");
        sub.toggleAttribute("data-here", here && p === stop.at);
        sub.toggleAttribute("data-later", i > e.stop || (here && p > stop.at));
        if (here && p === stop.at) sub.firstElementChild!.setAttribute("aria-current", "location");
        const branch = document.createElement("span");
        branch.append(sub);
        chapters.append(branch);
      });
      if (chapters.childElementCount > 0) item.append(chapters);
      list.append(item);
    });

    line!.hidden = stops.length === 0;
    if (list.innerHTML === drawn) return;
    drawn = list.innerHTML;
    const focused = document.activeElement instanceof HTMLElement && line!.contains(document.activeElement) ? document.activeElement : null;
    line!.style.setProperty("--rows", String(list.querySelectorAll(".memo-chip").length));
    line!.replaceChildren(list);
    if (focused) {
      const { stop, place, copyMemo } = focused.dataset;
      const again = copyMemo
        ? `[data-copy-memo="${copyMemo}"]`
        : `[data-stop="${stop}"]${focused.matches(".memo-ref-chapter") ? `[data-place="${place}"]` : ":not(.memo-ref-chapter)"}`;
      line!.querySelector<HTMLElement>(again)?.focus({ preventScroll: true });
    }
    showHere();
  }

  // showHere scrolls the group, if it is too low for the whole trail, until the
  // place the user is at is in its middle.
  function showHere(): void {
    const here = [...line!.querySelectorAll("[data-here]")].at(-1)?.getBoundingClientRect();
    const box = line!.getBoundingClientRect();
    if (here) line!.scrollTop += here.top + here.height / 2 - (box.top + box.height / 2);
  }
  new ResizeObserver(showHere).observe(line);

  line.addEventListener("click", (e) => {
    const button = e.target instanceof Element ? e.target.closest<HTMLElement>("[data-stop]") : null;
    if (!button) return;
    const { stop, place } = button.dataset;
    goTo(Number(stop), place === undefined ? undefined : Number(place));
  });

  // A memo renamed, or archived: if it is the one the trail is at, the trail ends.
  let present = true;
  document.addEventListener("live:refreshed", () => {
    const e = entry();
    const stop = stopsOf(e)?.[e.stop];
    const there = !stop || !!memoOf(stop.memo);
    if (present && !there) end();
    present = there;
    render();
  });

  // The page was opened: anew, again with a reload, or with Back from another page.
  history.scrollRestoration = "manual"; // arrive does it
  const state = (history.state as { trail?: { run: number; number: number } } | null)?.trail;
  const known = state && store.entries[`${state.run}.${state.number}`];
  if (state && known) {
    ({ run, number } = state);
  } else {
    run = ++store.last;
    stamp();
  }
  save();
  read();
  const [navigation] = performance.getEntriesByType("navigation");
  const back = navigation instanceof PerformanceNavigationTiming && navigation.type === "back_forward";
  // Once the fonts are there, which change the height of the text.
  void document.fonts.ready.then(() => {
    if (known && (stopsOf(known) || (back && known.view))) arrive();
    else visitAddress();
  });

  return { follow, end };
}
