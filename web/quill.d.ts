// The parts of Quill 2 that composer.ts uses. static/quill/quill.js defines
// the global Quill.

declare class Quill {
  constructor(container: HTMLElement, options: QuillOptions);
  static import(name: "delta"): typeof QuillDelta;
  static import(name: "formats/image"): typeof QuillImage;
  static import(name: "formats/link"): typeof QuillLink;
  static import(name: "blots/embed"): typeof QuillEmbed;
  static import(name: "ui/icons"): Record<string, unknown>;
  static find(node: Node): unknown; // the blot of a node
  static register(blot: unknown, overwrite: boolean): void;

  readonly root: HTMLElement; // the editable element
  readonly history: { clear(): void; cutoff(): void };
  readonly clipboard: { convert(content: { html: string }): QuillDelta };
  readonly uploader: { upload(range: QuillRange, files: Iterable<File>): void };
  readonly theme: { tooltip: QuillTooltip };

  enable(enabled: boolean): void;
  focus(options?: { preventScroll?: boolean }): void;
  hasFocus(): boolean;
  format(name: string, value: unknown, source?: QuillSource): void;
  formatLine(index: number, length: number, formats: Record<string, unknown>, source?: QuillSource): void;
  getContents(): QuillDelta;
  getFormat(index: number): Record<string, unknown>;
  getIndex(blot: unknown): number;
  getText(index: number, length: number): string;
  getLength(): number; // with the "\n" that always ends the text
  getLine(index: number): [{ length(): number } | null, number]; // the line and the offset in it
  getSelection(focus: true): QuillRange;
  getSelection(): QuillRange | null;
  on(event: "text-change", handler: (change: QuillDelta, old: QuillDelta, source: QuillSource) => void): void;
  off(event: "text-change", handler: (change: QuillDelta) => void): void;
  setContents(delta: QuillDelta): void;
  scrollRectIntoView(text: QuillRect): void; // the place is in the window
  setSelection(index: number, length?: number, source?: QuillSource): void;
  deleteText(index: number, length: number, source?: QuillSource): void;
  updateContents(delta: QuillDelta, source?: QuillSource): void;
}

type QuillSource = "user" | "api" | "silent";

interface QuillRange {
  index: number;
  length: number;
}

// The place of some text, in pixels of the window.
interface QuillRect {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

// The toolbar of the bubble theme.
interface QuillTooltip {
  readonly root: HTMLElement;
  readonly boundsContainer: HTMLElement;
  // Puts it at a text, given by its place in the editor in pixels of the window.
  position(text: { left: number; top: number; bottom: number; width: number }): number;
  show(): void; // the buttons
  cancel(): void; // leaves the field for a link's address
}

interface QuillOptions {
  theme: string;
  bounds: HTMLElement;
  placeholder: string;
  formats: string[];
  modules: Record<string, unknown>;
}

declare class QuillDelta {
  constructor(ops?: import("./markdown.js").Op[]);
  ops: import("./markdown.js").Op[];
  insert(content: string | Record<string, unknown>, attributes?: Record<string, unknown>): this;
  retain(length: number, attributes?: Record<string, unknown>): this;
  delete(length: number): this;
  transformPosition(index: number): number;
}

declare class QuillImage {
  static create(src: string): HTMLImageElement;
  static sanitize(src: string): string;
}

// An element within a line that is one character of the text.
declare class QuillEmbed {
  static blotName: string;
  static className: string;
  static tagName: string;
  static create(value: unknown): HTMLElement;
}

declare class QuillLink {
  static sanitize(url: string): string;
}
