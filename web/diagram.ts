// Diagrams: a code block in a memo's text with the language mermaid, as the
// server renders it (<pre><code class="language-mermaid">), is shown as the
// diagram it describes. Mermaid (static/mermaid, see its README) draws it as
// SVG, which takes the place of the code block as an image: images can be
// enlarged with a click, kept over updates and copied (see live.ts). Each is
// drawn twice, for light and for dark mode, and theme.ts tells when to swap
// them. Mermaid
// is large, so it is loaded only once there is a diagram to draw. A diagram
// that it cannot draw stays as code.

// The version of static/mermaid, so that browsers fetch it again when it
// changes: the server lets them keep it.
const version = "12.4.1";

interface Mermaid {
  initialize(config: Record<string, unknown>): void;
  render(id: string, text: string, container?: Element): Promise<{ svg: string }>;
}

declare global {
  interface Window {
    mermaid?: Mermaid;
  }
}

const selector = "[data-content] pre > code.language-mermaid";

// The images of a diagram, as data: URLs, for light and for dark mode.
interface Images {
  light: string;
  dark: string;
  key: string; // where the browser keeps that it is shown light in dark mode
}

// The images of the diagrams drawn, by their source; null for those that
// could not be drawn.
const drawn = new Map<string, Images | null>();
// The same images, by either of their URLs.
const byURL = new Map<string, Images>();
// Those being drawn.
const drawing = new Map<string, Promise<void>>();

let loading: Promise<Mermaid> | undefined;

// load loads Mermaid, once.
function load(): Promise<Mermaid> {
  loading ??= new Promise<Mermaid>((resolve, reject) => {
    const script = document.createElement("script");
    script.src = `/static/mermaid/mermaid.min.js?v=${version}`;
    script.onload = () => {
      const mermaid = window.mermaid;
      if (!mermaid) {
        reject(new Error("mermaid: not loaded"));
        return;
      }
      resolve(mermaid);
    };
    script.onerror = () => reject(new Error("mermaid: could not load"));
    document.head.append(script);
  });
  return loading;
}

// The classes that agents may highlight nodes with (see SubagentSystemPrompt
// in app/prompts.go): their fill and outline, light and dark.
type Theme = "light" | "dark";
const highlights = {
  good: { light: ["#dcfce7", "#15803d"], dark: ["#14432a", "#4ade80"] },
  bad: { light: ["#fee2e2", "#b91c1c"], dark: ["#4c1519", "#f87171"] },
  new: { light: ["#dbeafe", "#1d4ed8"], dark: ["#172f5c", "#60a5fa"] },
  muted: { light: ["#fafaf9", "#a8a29e"], dark: ["#1c1917", "#57534e"] },
} as const;

// Mermaid's dark theme gives shapes a white glow and the labels of lines a
// grey box; the box gets the colour of a card (--color-surface in dark mode).
const darkCSS =
  "*{filter:none!important}" +
  ".edgeLabel,.edgeLabel p,.edgeLabel span,.labelBkg{background-color:#1c1917!important}.edgeLabel rect{fill:#1c1917!important;opacity:1!important}";

function highlightCSS(theme: Theme): string {
  return Object.entries(highlights)
    .map(([name, colors]) => {
      const [fill, stroke] = colors[theme];
      const shapes = ["rect", "circle", "ellipse", "polygon", "path"].flatMap((s) => [
        `.node.${name} > ${s}`,
        `.node.${name} > .label-container ${s}`,
        `.node.${name} > .basic ${s}`,
      ]);
      return `${shapes.join(",")}{fill:${fill}!important;stroke:${stroke}!important}`;
    })
    .join("");
}

let count = 0;
// Mermaid draws one diagram at a time: it measures text in the page.
let queue = Promise.resolve();

// draw draws the diagram of source and keeps its image in drawn.
function draw(source: string): Promise<void> {
  let p = drawing.get(source);
  if (p) return p;
  p = (queue = queue.then(async () => {
    try {
      const mermaid = await load();
      const images = {
        light: await render(mermaid, source, "light"),
        dark: await render(mermaid, source, "dark"),
        key: `diagram-light:${hash(source)}`,
      };
      drawn.set(source, images);
      byURL.set(images.light, images);
      byURL.set(images.dark, images);
    } catch (err) {
      console.warn("diagram:", err);
      drawn.set(source, null);
    } finally {
      drawing.delete(source);
    }
  }));
  drawing.set(source, p);
  return p;
}

// render draws the diagram of source for a theme and returns its image.
async function render(mermaid: Mermaid, source: string, theme: Theme): Promise<string> {
  mermaid.initialize({
    startOnLoad: false,
    securityLevel: "strict",
    theme: theme === "dark" ? "dark" : "neutral",
    // The outlines in the dark theme fade into the background otherwise.
    themeVariables: theme === "dark" ? { useGradient: false } : {},
    // A diagram that defines classes means its own, also by these names.
    themeCSS: (theme === "dark" ? darkCSS : "") + (/\bclassDef\b/.test(source) ? "" : highlightCSS(theme)),
  });
  const id = `diagram-${++count}`;
  // Mermaid would draw at the end of the page. That gives the window a scrollbar
  // meanwhile, which makes a maximised memo narrower and moves its text.
  const desk = document.createElement("div");
  desk.style.cssText = "position: fixed; inset: 0; overflow: hidden; visibility: hidden; pointer-events: none";
  document.body.append(desk);
  try {
    return image((await mermaid.render(id, source, desk)).svg);
  } finally {
    desk.remove();
  }
}

// image returns the SVG as a data: URL, with its own size: Mermaid makes it as
// wide as where it is put. Mermaid writes the SVG as HTML, where a line break
// in a label is an unclosed <br>, but an image has to be XML: so it is read as
// HTML and written as XML. It throws if the result is not valid XML, as the
// browser could not show it.
function image(svg: string): string {
  const root = new DOMParser().parseFromString(svg, "text/html").querySelector("svg");
  if (!root) throw new Error("mermaid: no SVG");
  const [, , width, height] = (root.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number);
  if (width && height) {
    root.setAttribute("width", String(Math.ceil(width)));
    root.setAttribute("height", String(Math.ceil(height)));
    root.style.removeProperty("max-width");
  }
  const xml = new XMLSerializer().serializeToString(root);
  const invalid = new DOMParser().parseFromString(xml, "image/svg+xml").querySelector("parsererror");
  if (invalid) throw new Error(`mermaid: SVG is not valid XML: ${invalid.textContent}`);
  return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(xml);
}

// showDiagrams puts the diagrams drawn in the place of their code blocks in
// root, at once, and draws the others; once they are drawn, it puts them in
// the page. Done to a page fetched for an update before it is compared with
// this one, it keeps the diagrams that have not changed as they are.
export function showDiagrams(root: ParentNode): void {
  for (const code of root.querySelectorAll<HTMLElement>(selector)) {
    const source = code.textContent ?? "";
    const images = drawn.get(source);
    if (images) code.parentElement!.replaceWith(diagram(code.ownerDocument, images));
    else if (images === undefined) void draw(source).then(() => showDiagrams(document));
  }
}

// diagram returns a figure with the diagram's image and the button that shows
// it light in dark mode, for one with colours that are hard to read there.
function diagram(doc: Document, images: Images): HTMLElement {
  const figure = doc.createElement("figure");
  figure.dataset.diagramBox = "";
  const img = doc.createElement("img");
  img.alt = "Diagram";
  img.dataset.diagram = "";
  const button = doc.createElement("button");
  button.type = "button";
  button.dataset.diagramLight = "";
  button.title = "Light background";
  button.setAttribute("aria-label", "Light background");
  button.innerHTML = lightIcon;
  figure.append(img, button);
  paint(img, images);
  return figure;
}

const lightIcon =
  '<svg viewBox="0 0 16 16" class="fill-none stroke-current" stroke-width="1.5" aria-hidden="true"><circle cx="8" cy="8" r="5.5"/><path d="M8 2.5a5.5 5.5 0 0 1 0 11z" fill="currentColor"/></svg>';

// paint gives img the image to show now. One that the user chose to show
// light has data-light-panel, for its background in dark mode (input.css).
function paint(img: HTMLImageElement, images: Images): void {
  const light = shownLight(images.key);
  img.src = light ? images.light : images[theme()];
  img.toggleAttribute("data-light-panel", light);
  img.parentElement?.querySelector(":scope > [data-diagram-light]")?.setAttribute("aria-pressed", String(light));
}

// repaint paints the diagrams in the page, also one that is enlarged: all of
// them, or those with the given images.
function repaint(only?: Images): void {
  for (const img of document.querySelectorAll<HTMLImageElement>("img[src^='data:']")) {
    const images = byURL.get(img.src);
    if (images && (!only || images === only)) paint(img, images);
  }
}

// The choices made on this page, over those stored, by Images.key.
const chosen = new Map<string, boolean>();

function shownLight(key: string): boolean {
  let light = chosen.get(key);
  if (light === undefined) {
    try {
      light = localStorage.getItem(key) !== null;
    } catch {
      light = false; // storage is off
    }
    chosen.set(key, light);
  }
  return light;
}

document.addEventListener("click", (e) => {
  const button = e.target instanceof Element ? e.target.closest("button[data-diagram-light]") : null;
  const images = byURL.get(button?.parentElement?.querySelector("img")?.src ?? "");
  if (!images) return;
  const light = !shownLight(images.key);
  chosen.set(images.key, light);
  try {
    if (light) localStorage.setItem(images.key, "");
    else localStorage.removeItem(images.key);
  } catch {
    // Storage is off or full: the choice lasts until the page is left.
  }
  repaint(images);
});

// hash returns a short name for a diagram's source (FNV-1a), so that the
// choice for it is kept until the diagram changes.
function hash(source: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < source.length; i++) h = Math.imul(h ^ source.charCodeAt(i), 0x01000193);
  return (h >>> 0).toString(16);
}

// stripDiagramButtons leaves only the images of the diagrams in a copy of a
// memo's text.
export function stripDiagramButtons(copy: ParentNode): void {
  for (const box of copy.querySelectorAll("[data-diagram-box]")) box.replaceWith(...box.querySelectorAll("img"));
}

// theme is the one shown, which theme.ts sets.
function theme(): Theme {
  return document.documentElement.dataset.theme === "dark" ? "dark" : "light";
}

// lightImage returns the light image of the diagram whose image is at url,
// and other URLs as they are: what is copied goes onto light pages.
export function lightImage(url: string): string {
  return byURL.get(url)?.light ?? url;
}

document.addEventListener("themechange", () => repaint());
