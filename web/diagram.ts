// Diagrams: a code block in a memo's text with the language mermaid, as the
// server renders it (<pre><code class="language-mermaid">), is shown as the
// diagram it describes. Mermaid (static/mermaid, see its README) draws it as
// SVG, which takes the place of the code block as an image: images can be
// enlarged with a click, kept over updates and copied (see live.ts). Mermaid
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

// The images of the diagrams drawn, by their source; "" for those that could
// not be drawn.
const drawn = new Map<string, string>();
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
      mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: "neutral" });
      resolve(mermaid);
    };
    script.onerror = () => reject(new Error("mermaid: could not load"));
    document.head.append(script);
  });
  return loading;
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
      const { svg } = await mermaid.render(`diagram-${++count}`, source);
      drawn.set(source, image(svg));
    } catch (err) {
      console.warn("diagram:", err);
      drawn.set(source, "");
    } finally {
      // Mermaid draws in an element of its own, "d" and the ID, and leaves it
      // in the page when it fails.
      document.getElementById(`ddiagram-${count}`)?.remove();
      drawing.delete(source);
    }
  }));
  drawing.set(source, p);
  return p;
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
    const src = drawn.get(source);
    if (src) code.parentElement!.replaceWith(diagram(code.ownerDocument, src));
    else if (src === undefined) void draw(source).then(() => showDiagrams(document));
  }
}

function diagram(doc: Document, src: string): HTMLImageElement {
  const img = doc.createElement("img");
  img.src = src;
  img.alt = "Diagram";
  img.dataset.diagram = "";
  return img;
}
