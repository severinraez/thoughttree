// Stages one mockup scene on a static copy of the idea page. The scene is the
// URL's hash, for example mock.html#a-drag. Mockup only: nothing here is wired up.
(() => {
  const ids = { go: "03609780", getting: "70833cfd", stay: "3f510643", pack: "53c7e291" };
  const canvas = document.getElementById("canvas");
  const memo = (k) => document.getElementById(ids[k]);
  const linkY = Number(canvas.dataset.linkY);
  const box = (k) => {
    const m = memo(k);
    const s = getComputedStyle(m);
    const x = Number(s.getPropertyValue("--x"));
    const y = Number(s.getPropertyValue("--y"));
    return { x, y, w: m.offsetWidth, h: m.offsetHeight, l: x, r: x + m.offsetWidth, hy: y + linkY };
  };
  // at returns the centre of an element in canvas coordinates.
  const at = (el) => {
    const c = canvas.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    return { x: r.left + r.width / 2 - c.left, y: r.top + r.height / 2 - c.top };
  };
  const ns = "http://www.w3.org/2000/svg";
  const overlay = document.createElementNS(ns, "svg");
  overlay.setAttribute("class", "mk-overlay");
  overlay.setAttribute("width", canvas.offsetWidth);
  overlay.setAttribute("height", canvas.offsetHeight);
  canvas.append(overlay);

  const curve = (x1, y1, x2, y2) => {
    const mx = (x1 + x2) / 2;
    return `M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`;
  };
  const line = (d, { color = "#059669", width = 2, dash = "", end = true, x2, y2 } = {}) => {
    const p = document.createElementNS(ns, "path");
    p.setAttribute("d", d);
    p.setAttribute("fill", "none");
    p.setAttribute("stroke", color);
    p.setAttribute("stroke-width", width);
    p.setAttribute("stroke-linecap", "round");
    if (dash) p.setAttribute("stroke-dasharray", dash);
    overlay.append(p);
    if (end && x2 !== undefined) {
      const c = document.createElementNS(ns, "circle");
      c.setAttribute("cx", x2);
      c.setAttribute("cy", y2);
      c.setAttribute("r", 4);
      c.setAttribute("fill", color);
      overlay.append(c);
    }
  };
  const drag = (x1, y1, x2, y2, opts = {}) => line(curve(x1, y1, x2, y2), { ...opts, x2, y2 });

  const put = (cls, x, y, html = "") => {
    const el = document.createElement("div");
    el.className = cls;
    el.style.left = `${x}px`;
    el.style.top = `${y}px`;
    el.innerHTML = html;
    canvas.append(el);
    return el;
  };
  const cursor = (x, y, kind = "arrow") => {
    const shapes = {
      arrow: '<path d="M1 1v17l4.5-4.5 3 6.5 2.5-1-3-6.5H14z" fill="#1c1917" stroke="white" stroke-width="1.2"/>',
      grab: '<path d="M1 1v17l4.5-4.5 3 6.5 2.5-1-3-6.5H14z" fill="#1c1917" stroke="white" stroke-width="1.2"/><circle cx="15" cy="17" r="4" fill="#059669" stroke="white"/>',
      no: '<path d="M1 1v17l4.5-4.5 3 6.5 2.5-1-3-6.5H14z" fill="#1c1917" stroke="white" stroke-width="1.2"/><circle cx="15" cy="17" r="4" fill="white" stroke="#e11d48" stroke-width="1.5"/><path d="M12.2 19.8l5.6-5.6" stroke="#e11d48" stroke-width="1.5"/>',
    };
    const el = put("mk-cursor", x, y, `<svg viewBox="0 0 20 24" width="20" height="24">${shapes[kind]}</svg>`);
    return el;
  };
  const caption = (title, text) => {
    const el = document.createElement("div");
    el.className = "mk-caption";
    el.innerHTML = `<strong>${title}</strong>${text}`;
    document.body.append(el);
  };
  const cls = (k, c) => memo(k).classList.add(c);
  const chain =
    '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.5 9.5a2.5 2.5 0 0 0 3.5 0l2.5-2.5a2.5 2.5 0 0 0-3.5-3.5l-.75.75M9.5 6.5a2.5 2.5 0 0 0-3.5 0L3.5 9a2.5 2.5 0 0 0 3.5 3.5l.75-.75"/></svg>';
  // linkButton puts option A's button into a memo's header, left of Archive.
  const linkButton = (k, state = "") => {
    const b = document.createElement("span");
    b.className = `mk-linkbtn ${state}`;
    b.title = "Link: drag onto another memo";
    b.innerHTML = chain;
    document.getElementById(`archive-${ids[k]}`).before(b);
    return b;
  };
  const dots = (k, hot = "") => {
    const b = box(k);
    put(`mk-dot ${hot === "l" ? "hot" : hot === "l-on" ? "on" : ""}`, b.l, b.hy);
    put(`mk-dot ${hot === "r" ? "hot" : hot === "r-on" ? "on" : ""}`, b.r, b.hy);
  };
  const chip = (k, title) => {
    const body = document.getElementById(`body-${ids[k]}`);
    let row = [...body.children].find((c) => c.querySelector('a[href^="#"]'));
    if (!row) {
      row = document.createElement("div");
      row.className = "memo-text sticky left-0 flex flex-wrap gap-1 px-4 pb-2.5";
      body.append(row);
    }
    const a = document.createElement("a");
    a.href = "#";
    a.className = "rounded-full bg-stone-100 px-2 py-0.5 text-xs text-stone-600 mk-newchip";
    a.textContent = `→ ${title}`;
    row.append(a);
    body.scrollTop = body.scrollHeight;
  };

  const scenes = {
    "a-hover"() {
      const b = linkButton("pack", "hover");
      ["go", "getting", "stay"].forEach((k) => linkButton(k));
      const p = at(b);
      cursor(p.x - 2, p.y - 2);
      put("mk-tip", p.x - 90, p.y + 18, "Drag onto a memo to link it");
      caption(
        "A · Link button in the header: hover",
        "Every memo gets a chain button next to Archive. Pressing it and dragging pulls out a link.",
      );
    },
    "a-drag"() {
      const b = linkButton("pack", "active");
      ["go", "getting", "stay"].forEach((k) => linkButton(k));
      const p = at(b);
      const c = { x: 700, y: 470 };
      drag(p.x, p.y, c.x, c.y);
      cls("pack", "mk-source");
      cls("stay", "mk-target");
      cls("go", "mk-candidate");
      cls("getting", "mk-candidate");
      cursor(c.x, c.y, "grab");
      put("mk-pill", c.x + 22, c.y + 18, "Link to “Where to stay”");
      caption(
        "A · Link button: dragging",
        "The link follows the pointer from the button. Drop anywhere on a memo; the one under the pointer lights up. Esc or dropping on the canvas cancels.",
      );
    },
    "b-hover"() {
      dots("pack", "l-on");
      const b = box("pack");
      cursor(b.l + 1, b.hy + 2);
      put("mk-tip", b.l - 170, b.hy + 22, "Drag from a dot to link");
      caption(
        "B · Connector dots: hover",
        "Hovering a memo shows a dot on each side of its header, where links attach. No new button in the header.",
      );
    },
    "b-drag"() {
      const s = box("pack");
      const t = box("stay");
      dots("pack", "l");
      dots("stay", "r");
      drag(s.l, s.hy, t.r, t.hy, { end: false });
      cls("stay", "mk-target");
      cls("go", "mk-candidate");
      cls("getting", "mk-candidate");
      const c = { x: 760, y: 450 };
      cursor(c.x, c.y, "grab");
      put("mk-pill", c.x + 22, c.y + 18, "Link to “Where to stay”");
      caption(
        "B · Connector dots: dragging",
        "Over a memo the link snaps to its nearest dot, so you see the link as it will be drawn. Dropping anywhere on the memo counts, not only on the dot.",
      );
    },
    "c-drag"() {
      const s = box("pack");
      const head = document.getElementById(`head-${ids.pack}`);
      const badge = document.createElement("span");
      badge.className = "mk-altbadge";
      badge.innerHTML = `${chain.replace("<svg", '<svg width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.5"')} linking`;
      head.querySelector("h2").after(badge);
      cls("pack", "mk-source");
      cls("stay", "mk-target");
      const c = { x: 700, y: 470 };
      drag(s.l + 60, s.hy, c.x, c.y);
      cursor(c.x, c.y, "grab");
      put("mk-pill", c.x + 22, c.y + 18, "Link to “Where to stay”");
      caption(
        "C · Alt + drag the header",
        "Dragging a header moves the memo as today; holding Alt (or Shift) turns the same drag into a link. Nothing new on screen, but nobody finds it without a hint.",
      );
    },
    refuse() {
      const s = box("stay");
      dots("stay", "r");
      const c = { x: 230, y: 300 };
      drag(s.r, s.hy, c.x, c.y, { color: "#a8a29e", dash: "5 4" });
      cls("go", "mk-refuse");
      cls("stay", "mk-source");
      cls("pack", "mk-candidate");
      cls("getting", "mk-candidate");
      cursor(c.x, c.y, "no");
      put("mk-pill no", c.x + 22, c.y + 18, "Already linked");
      caption(
        "Any option · a memo it can't link to",
        "Memos already linked (and the memo itself) are greyed out while dragging; dropping there does nothing. Memos it can link to get a faint outline.",
      );
    },
    done() {
      const s = box("stay");
      const t = box("pack");
      line(curve(s.r, s.hy, t.l, t.hy), { width: 2, end: false });
      chip("stay", "Packing list");
      chip("pack", "Where to stay");
      memo("pack").style.outline = "2px solid #6ee7b7";
      memo("pack").style.outlineOffset = "2px";
      put(
        "mk-toast",
        640,
        625,
        "<span>Linked “Where to stay” and “Packing list”<br><small style=\"color:#a8a29e\">The control agent hears about it on its next turn.</small></span><b>Undo</b>",
      );
      caption(
        "Any option · after the drop",
        "The link is saved right away (both memos get a chip, like links agents make). The new link and the memo flash; a toast offers Undo, and says the control agent is told on its next turn.",
      );
    },
    // Unlinking, on the existing link between "Where to go" and "Where to stay".
    "u-chip"() {
      const a = [...document.querySelectorAll(`#body-${ids.go} a[href^="#"]`)].find((x) =>
        x.textContent.includes("Where to stay"),
      );
      a.classList.add("mk-chip-hover");
      const x = document.createElement("span");
      x.className = "mk-chip-x";
      x.innerHTML = '<svg viewBox="0 0 16 16" width="10" height="10" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg>';
      a.append(x);
      const p = at(x);
      cursor(p.x - 2, p.y - 2);
      put("mk-tip", p.x - 40, p.y + 20, "Unlink “Where to stay”");
      const path = document.querySelector(`path[data-from="${ids.go}"][data-to="${ids.stay}"]`);
      line(path.getAttribute("d"), { color: "#e11d48", width: 2, dash: "4 4", end: false });
      caption(
        "U1 · × on the link chip",
        "Hovering a link chip in a memo shows an ×. The link it would remove is highlighted on the canvas. Click: unlinked, with an Undo toast as after linking.",
      );
    },
    "u-line"() {
      const path = document.querySelector(`path[data-from="${ids.go}"][data-to="${ids.stay}"]`);
      line(path.getAttribute("d"), { color: "#44403c", width: 2.5, end: false });
      const len = path.getTotalLength();
      const mid = path.getPointAtLength(len / 2);
      const b = put(
        "mk-linkx",
        mid.x,
        mid.y,
        '<svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M4 4l8 8M12 4l-8 8"/></svg>',
      );
      cursor(mid.x + 4, mid.y + 4);
      put("mk-tip", mid.x + 20, mid.y + 28, "Unlink “Where to go” and “Where to stay”");
      caption(
        "U2 · Hover the link on the canvas",
        "Hovering a link (with a wide invisible hit area) darkens it and shows an × in its middle. Click: unlinked, with Undo.",
      );
    },
    "u-drag"() {
      const s = box("go");
      const t = box("stay");
      const path = document.querySelector(`path[data-from="${ids.go}"][data-to="${ids.stay}"]`);
      path.style.opacity = "0";
      dots("go", "r-on");
      dots("stay", "");
      const c = { x: 330, y: 540 };
      drag(s.r, s.hy, c.x, c.y, { color: "#e11d48", dash: "5 4" });
      cursor(c.x, c.y, "no");
      put("mk-pill unlink", c.x + 22, c.y + 18, "Release to unlink");
      caption(
        "U3 · Pull the link off its dot (goes with B)",
        "Grab a link where it meets a memo's dot and drag its end away; releasing on the empty canvas removes it, dropping on another memo moves it there.",
      );
    },
  };
  (scenes[location.hash.slice(1)] ?? (() => {}))();
})();
