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
  render(id: string, text: string): Promise<{ svg: string }>;
}

declare global {
  interface Window {
    mermaid?: Mermaid;
  }
}

const selector = "[data-content] pre > code.language-mermaid";

// The images of a diagram, as data: URLs, for light and for dark mode. They
// are the same for a diagram with colours of its own.
interface Images {
  light: string;
  dark: string;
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

// ownColors matches the source of a diagram that sets colours itself: they
// are chosen for a light background, so in dark mode it keeps its light image,
// on a light panel (data-own-colors in input.css). Matching too much does no
// harm. Outlines (stroke) alone go with both.
const ownColors = /\b(fill|color)\s*:|\btheme(Variables|CSS)?["']?\s*:|^\s*(rect\s+rgb|box\b)|\bUpdate\w*Style\b/im;

// The classes that agents may highlight nodes with (see SubagentSystemPrompt
// in app/prompts.go): their fill and outline, light and dark.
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

function highlightCSS(theme: keyof Images): string {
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
      const light = await render(mermaid, source, "light");
      const images = { light, dark: ownColors.test(source) ? light : await render(mermaid, source, "dark") };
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
async function render(mermaid: Mermaid, source: string, theme: keyof Images): Promise<string> {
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
  try {
    return image((await mermaid.render(id, source)).svg);
  } finally {
    // Mermaid draws in an element of its own, "d" and the ID, and leaves it
    // in the page when it fails.
    document.getElementById(`d${id}`)?.remove();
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

function diagram(doc: Document, images: Images): HTMLImageElement {
  const img = doc.createElement("img");
  img.src = images[theme()];
  img.alt = "Diagram";
  img.dataset.diagram = "";
  img.toggleAttribute("data-own-colors", images.light === images.dark);
  return img;
}

// theme is the one shown, which theme.ts sets.
function theme(): keyof Images {
  return document.documentElement.dataset.theme === "dark" ? "dark" : "light";
}

// lightImage returns the light image of the diagram whose image is at url,
// and other URLs as they are: what is copied goes onto light pages.
export function lightImage(url: string): string {
  return byURL.get(url)?.light ?? url;
}

// Swap the diagrams, also one that is enlarged.
document.addEventListener("themechange", () => {
  for (const img of document.querySelectorAll<HTMLImageElement>("img[src^='data:']")) {
    const images = byURL.get(img.src);
    if (images) img.src = images[theme()];
  }
});
