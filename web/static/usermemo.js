// User memos: the memos that the user writes, which agents don't see. The View
// and Edit buttons of a card show its text or its editor.
//
// The editor is Quill, or a field with the Markdown for texts that have
// something Quill can't show. Which one is not a list of what Quill can do: a
// text fits if it looks the same after it went through Quill (fit). While the
// user writes in Quill, characters that would be such Markdown bring the field
// (rawmarkdown.ts). It stays until the user presses "Markdown" or opens the
// memo again.
//
// The text is saved a moment after the last change. Live updates leave the
// editor alone, as it is not data-live, and the card keeps data-editing.
import { bindings, copyFile, fitZoom, imageRef, keepFilePath, prepare } from "./composer.js";
import { toMarkdown } from "./markdown.js";
import { countSpecials, hasSpecials, withRaw } from "./rawmarkdown.js";
const Delta = Quill.import("delta");
// saveDelay is how long after a change the text is saved, in milliseconds.
const saveDelay = 800;
class Editor {
    card;
    base; // the URL of the idea
    url;
    title;
    plain;
    rich;
    note;
    state;
    conflict;
    markdown;
    picker;
    limits;
    quill;
    saved = { version: 0, title: "", content: "" };
    changes = 0; // how many there have been
    savedChanges = 0; // how many of them are saved
    problem = false; // the last save failed
    storing = false;
    timer;
    saving = Promise.resolve(true);
    adding = Promise.resolve();
    uploads = 0;
    // While nothing was done since Quill gave way to the field: the field's text,
    // and what was in Quill, for Ctrl+Z.
    before;
    constructor(card) {
        this.card = card;
        this.url = card.dataset.userMemo;
        this.base = this.url.replace(/\/user-memos\/.*/, "");
        this.title = this.part("[data-user-title]");
        this.plain = this.part("[data-plain]");
        this.rich = this.part("[data-rich]");
        this.note = this.part("[data-user-note]");
        this.state = this.part("[data-user-state]");
        this.conflict = this.part("[data-user-conflict]");
        this.markdown = this.part("[data-user-markdown]");
        this.picker = this.part("[data-user-files]");
        this.limits = {
            types: (this.picker.dataset.imageTypes ?? "").split(","),
            imageSize: Number(this.picker.dataset.maxImageSize),
            files: Infinity,
            fileSize: Number(this.picker.dataset.maxFileSize),
        };
        this.title.addEventListener("input", () => this.changed());
        this.title.addEventListener("keydown", (e) => {
            if (e.key !== "Enter" || e.isComposing)
                return;
            e.preventDefault();
            this.focus();
        });
        this.plain.addEventListener("input", () => this.changed());
        this.plain.addEventListener("keydown", (e) => {
            if (!(e.ctrlKey || e.metaKey) || e.shiftKey || e.key.toLowerCase() !== "z")
                return;
            if (!this.before || this.before.text !== this.plain.value)
                return;
            e.preventDefault();
            const { delta, at } = this.before;
            this.showRich(delta);
            this.quill.setSelection(at);
            this.changed();
        });
        this.plain.addEventListener("paste", (e) => {
            if (!e.clipboardData?.files.length || e.clipboardData.types.includes("text/plain"))
                return;
            e.preventDefault();
            this.add([...e.clipboardData.files]);
        });
        this.markdown.addEventListener("click", () => void this.toggleMarkdown());
        this.part("[data-user-pick]").addEventListener("click", () => this.picker.click());
        this.picker.addEventListener("change", () => {
            this.add([...(this.picker.files ?? [])]);
            this.picker.value = "";
        });
        this.part("[data-user-overwrite]").addEventListener("click", () => void this.overwrite());
        this.part("[data-user-reload]").addEventListener("click", () => void this.reload());
        // Escape goes back to the text. In the field for a link's address it is
        // Quill's. Before the listeners that shrink a maximised memo.
        card.addEventListener("keydown", (e) => {
            if (e.key !== "Escape" || e.isComposing || !this.editing || !(e.target instanceof Element))
                return;
            if (e.target.closest(".ql-tooltip") || !e.target.closest("[data-user-editor], [data-user-title]"))
                return;
            e.preventDefault();
            e.stopPropagation();
            void this.close();
        }, { capture: true });
    }
    part(selector) {
        return this.card.querySelector(selector);
    }
    get editing() {
        return this.card.hasAttribute("data-editing");
    }
    // atRisk reports whether changes would be lost with the page, because leaving
    // can't save them.
    get atRisk() {
        if (this.uploads > 0)
            return true;
        if (this.changes === this.savedChanges)
            return false;
        // Browsers send at most 64 KB when a page is gone.
        return this.problem || this.storing || this.title.value.length + this.content().length > 15_000;
    }
    content() {
        return this.rich.hidden ? this.plain.value : toMarkdown(this.quill.getContents().ops, imageRef);
    }
    // open shows the editor with the memo as it is stored now.
    async open() {
        if (this.editing)
            return;
        try {
            await this.load();
        }
        catch (err) {
            alert(err.message);
            return;
        }
        document.getSelection()?.removeAllRanges(); // a double click selected a word
        this.show(true);
        if (this.saved.title === "" && this.saved.content === "")
            this.title.focus({ preventScroll: true });
        else
            this.focus();
    }
    // close saves the text and shows it, once the page has it.
    async close() {
        if (!this.editing)
            return;
        const wrote = this.changes > 0;
        if (!(await this.save()))
            return; // the bar says why
        if (wrote)
            await refreshed();
        this.show(false);
    }
    show(editing) {
        const inside = this.card.contains(document.activeElement);
        this.card.toggleAttribute("data-editing", editing);
        this.part("[data-user-view]").setAttribute("aria-pressed", String(!editing));
        this.part("[data-user-edit]").setAttribute("aria-pressed", String(editing));
        if (!editing && inside)
            this.part("[data-user-edit]").focus({ preventScroll: true });
    }
    async load() {
        const res = await request(this.url);
        if (!res.ok)
            throw new Error(await problemOf(res));
        this.saved = (await res.json());
        const { title, content } = this.saved;
        this.title.value = title;
        const fit = await this.fit(content);
        if (fit.delta)
            this.showRich(fit.delta);
        else
            this.showPlain(content, fit.reason);
        clearTimeout(this.timer);
        this.changes = this.savedChanges = 0;
        this.problem = false;
        this.conflict.hidden = true;
        this.say("");
    }
    focus() {
        if (!this.plain.hidden) {
            this.plain.focus({ preventScroll: true });
        }
        else {
            this.quill.focus({ preventScroll: true });
            this.quill.setSelection(this.quill.getLength() - 1);
        }
    }
    // --- The two editors ---
    showRich(delta) {
        this.quill ??= this.makeQuill();
        this.quill.setContents(delta);
        this.quill.history.clear();
        this.before = undefined;
        this.rich.hidden = false;
        this.plain.hidden = true;
        this.markdown.setAttribute("aria-pressed", "false");
        this.markdown.disabled = false;
        this.markdown.title = "Edit the text as Markdown";
        this.explain("");
    }
    showPlain(text, reason = "") {
        this.plain.value = text;
        this.rich.hidden = true;
        this.plain.hidden = false;
        this.markdown.setAttribute("aria-pressed", "true");
        this.lock(reason);
    }
    // lock allows going back to Quill, or not, for the reason.
    lock(reason) {
        this.markdown.disabled = reason !== "";
        this.markdown.title = reason ? `Only Markdown can show ${reason}` : "Edit the text with formatting";
        this.explain(reason && `Shown as Markdown because of ${reason}.`);
    }
    explain(text) {
        this.note.textContent = text;
        this.note.hidden = text === "";
    }
    async toggleMarkdown() {
        if (this.plain.hidden) {
            const at = this.quill.getSelection()?.index ?? this.quill.getLength() - 1;
            this.toPlain(this.quill.getContents(), at);
            return;
        }
        const text = this.plain.value;
        try {
            const fit = await this.fit(text);
            if (this.plain.value !== text)
                return; // changed meanwhile
            if (fit.delta) {
                this.showRich(fit.delta);
                this.focus();
            }
            else {
                this.lock(fit.reason);
            }
        }
        catch (err) {
            this.fail(err);
        }
    }
    // toPlain goes on in the field with what is in Quill, with the cursor in the
    // same place. Markdown among the characters counts then.
    toPlain(delta, at, reason = "") {
        const { text, cursor } = withRaw(delta.ops, at, imageRef);
        this.showPlain(text, reason);
        this.plain.focus({ preventScroll: true });
        this.plain.setSelectionRange(cursor, cursor);
    }
    makeQuill() {
        const holder = document.createElement("div");
        this.rich.append(holder);
        const quill = new Quill(holder, {
            theme: "bubble",
            bounds: this.card.closest("main") ?? document.body,
            placeholder: "Write…",
            formats: ["bold", "italic", "code", "link", "list", "indent", "blockquote", "image"],
            modules: {
                toolbar: [["bold", "italic", "code", "link"], [{ list: "bullet" }, { list: "ordered" }, "blockquote"]],
                keyboard: { bindings },
                clipboard: {
                    matchers: [
                        [
                            "img",
                            (img, delta) => {
                                if (imageRef(img.getAttribute("src") ?? ""))
                                    return delta;
                                this.say("Images in pasted text are left out. Copy an image by itself to add it.");
                                return new Delta();
                            },
                        ],
                        keepFilePath,
                        ["script, noscript, template, title", () => new Delta()],
                    ],
                },
            },
        });
        quill.root.setAttribute("role", "textbox");
        quill.root.setAttribute("aria-multiline", "true");
        quill.root.setAttribute("aria-label", "Text");
        for (const button of holder.querySelectorAll(".ql-toolbar button"))
            button.setAttribute("title", button.getAttribute("aria-label") ?? "");
        fitZoom(quill, holder);
        quill.uploader.upload = (range, files) => {
            if (range.length > 0)
                quill.deleteText(range.index, range.length, "user");
            quill.setSelection(range.index);
            this.add([...files]);
        };
        quill.on("text-change", (_change, old, source) => {
            if (source !== "user")
                return;
            const now = quill.getContents();
            if (countSpecials(now.ops) > countSpecials(old.ops)) {
                // After Quill is done with the key, and has moved the cursor.
                setTimeout(() => {
                    if (this.rich.hidden)
                        return;
                    const delta = quill.getContents();
                    const at = quill.getSelection()?.index ?? delta.ops.length;
                    this.toPlain(delta, at);
                    this.before = { text: this.plain.value, delta, at };
                    this.explain("Now Markdown, as formatted text can't show this. Ctrl+Z keeps your characters as plain text.");
                });
            }
            this.changed();
        });
        // Pasted Markdown that Quill can't show stays Markdown. Formatted text
        // comes with HTML, and is Quill's.
        quill.root.addEventListener("paste", (e) => {
            const data = e.clipboardData;
            const text = data?.getData("text/plain").replace(/\r\n?/g, "\n") ?? "";
            const formatted = /<(h[1-6]|table|pre|hr|ul|ol|blockquote|del|b|strong|em|i|code)\b/i.test(data?.getData("text/html") ?? "");
            const range = quill.getSelection();
            if (!data || data.files.length > 0 || formatted || !range || !hasSpecials(text))
                return;
            e.preventDefault();
            e.stopPropagation();
            const delta = quill.getContents();
            if (range.length > 0)
                quill.deleteText(range.index, range.length, "silent");
            this.toPlain(quill.getContents(), range.index);
            const at = this.plain.selectionStart;
            const [above, below] = [this.plain.value.slice(0, at), this.plain.value.slice(at)];
            this.insert((above.trim() && !above.endsWith("\n\n") ? "\n\n" : "") + text.trim() + (below.trim() && !below.startsWith("\n\n") ? "\n\n" : ""));
            this.before = { text: this.plain.value, delta, at: range.index };
            this.explain("Now Markdown, as formatted text can't show what you pasted. Ctrl+Z goes back.");
            this.changed();
        }, { capture: true });
        return quill;
    }
    // insert puts text at the cursor of the field, or in place of from to to, as
    // a step for its undo.
    insert(text, from = this.plain.selectionStart, to = this.plain.selectionEnd) {
        const { plain } = this;
        const { selectionStart, selectionEnd } = plain;
        const focused = document.activeElement === plain;
        if (focused) {
            plain.setSelectionRange(from, to);
            // The only way that keeps the undo history.
            if (text === "" ? document.execCommand("delete") : document.execCommand("insertText", false, text)) {
                if (selectionStart >= to && (from !== selectionStart || to !== selectionEnd)) {
                    const by = text.length - (to - from);
                    plain.setSelectionRange(selectionStart + by, selectionEnd + by);
                }
                return;
            }
        }
        plain.setRangeText(text, from, to, from === selectionStart && to === selectionEnd ? "end" : "preserve");
    }
    // fit finds out whether Quill can show a text, by comparing how it looks
    // before and after.
    async fit(text) {
        if (text.trim() === "")
            return { delta: new Delta() };
        const html = await this.preview(text);
        const page = new DOMParser().parseFromString(html, "text/html");
        // Quill has an empty line where a new paragraph begins.
        for (const p of page.querySelectorAll("p + p"))
            p.insertAdjacentHTML("beforebegin", "<p><br></p>");
        this.quill ??= this.makeQuill();
        const delta = this.quill.clipboard.convert({ html: page.body.innerHTML });
        const back = toMarkdown(delta.ops, imageRef);
        if ((await this.preview(back)) === html)
            return { delta };
        const reasons = [
            ["code.language-mermaid", "the diagram"],
            ["pre", "the code block"],
            ["table", "the table"],
            ["h1, h2, h3, h4, h5, h6", "the heading"],
            ["hr", "the line"],
            ["input", "the checklist"],
            ["del", "the strikethrough text"],
            ["li p", "the paragraphs in a list"],
            ["blockquote li", "the list in a quote"],
        ];
        return { reason: reasons.find(([selector]) => page.querySelector(selector))?.[1] ?? "its formatting" };
    }
    async preview(text) {
        const res = await request(`${this.base}/preview`, new URLSearchParams({ text }));
        if (!res.ok)
            throw new Error(await problemOf(res));
        return res.text();
    }
    // --- Images and files ---
    // add uploads the files and puts them at the cursor.
    add(files) {
        if (files.length === 0)
            return;
        this.uploads++;
        this.say("Uploading…");
        this.adding = this.adding.then(async () => {
            let problem = "";
            for (const file of files) {
                try {
                    await this.upload(file);
                }
                catch (err) {
                    problem = err.message;
                }
            }
            this.uploads--;
            this.changed();
            if (problem)
                this.say(problem);
        });
    }
    async upload(file) {
        // Where it goes: an empty text in the field, a place in Quill that moves
        // along with changes. The user may change editors meanwhile.
        const mark = `![Uploading ${file.name.replace(/[[\]\\]/g, "")}…]()`;
        let at = 0;
        const follow = (change) => (at = change.transformPosition(at));
        const inPlain = this.rich.hidden;
        if (inPlain) {
            this.insert(mark);
        }
        else {
            at = this.quill.getSelection()?.index ?? this.quill.getLength() - 1;
            this.quill.on("text-change", follow);
        }
        let url = "";
        const isImage = this.limits.types.includes(file.type);
        const name = isImage ? file.name.replace(/\.\w+$/, "") : file.name;
        try {
            const data = isImage ? await prepare(file, this.limits) : await copyFile(file, this.limits);
            const form = new FormData();
            form.set(isImage ? "image" : "file", data, file.name);
            const res = await request(`${this.base}/uploads`, form);
            if (!res.ok)
                throw new Error(await problemOf(res));
            url = await res.text();
        }
        finally {
            this.quill?.off("text-change", follow);
            const text = url && toMarkdown([isImage ? { insert: { image: url }, attributes: { alt: name } } : { insert: name, attributes: { link: url } }], imageRef);
            const marked = this.plain.value.indexOf(mark);
            if (inPlain && marked >= 0 && this.rich.hidden) {
                this.insert(text, marked, marked + mark.length);
            }
            else if (url && this.rich.hidden) {
                this.insert(text);
            }
            else if (url) {
                const quill = this.quill;
                const where = Math.min(inPlain ? quill.getLength() - 1 : at, quill.getLength() - 1);
                const change = new Delta().retain(where);
                if (isImage)
                    change.insert({ image: url }, { alt: name });
                else
                    change.insert(name, { link: url }).insert(" ");
                quill.history.cutoff();
                quill.updateContents(change, "user");
                quill.history.cutoff();
                quill.setSelection(where + (isImage ? 1 : name.length + 1));
            }
        }
    }
    // --- Saving ---
    changed() {
        this.changes++;
        if (!this.conflict.hidden)
            return;
        if (this.uploads === 0)
            this.say("");
        clearTimeout(this.timer);
        this.timer = window.setTimeout(() => void this.save(), saveDelay);
    }
    // save stores what is not stored yet, after what is being added or saved. It
    // reports whether all of it is stored.
    save(leaving = false) {
        clearTimeout(this.timer);
        if (leaving)
            return this.store(true); // no time to wait
        return (this.saving = this.saving.then(async () => {
            await this.adding;
            return this.store(false);
        }));
    }
    async store(leaving) {
        if (!this.conflict.hidden)
            return false;
        const changes = this.changes;
        if (changes === this.savedChanges)
            return true;
        const content = this.content();
        const inPlain = this.rich.hidden;
        this.storing = true;
        try {
            const form = new URLSearchParams({ version: String(this.saved.version), title: this.title.value, content });
            const res = await request(this.url, form, leaving);
            if (res.status === 412) {
                const other = (await res.json());
                // It may be this text, if the answer to an earlier try was lost.
                if (other.content !== content || other.title !== this.title.value.trim()) {
                    this.problem = true;
                    this.conflict.hidden = false;
                    this.say("Not saved");
                    return false;
                }
                this.saved = other;
            }
            else if (!res.ok) {
                throw new Error(await problemOf(res));
            }
            else {
                this.saved = (await res.json());
            }
        }
        catch (err) {
            this.fail(err);
            return false;
        }
        finally {
            this.storing = false;
        }
        this.savedChanges = changes;
        this.problem = false;
        if (this.changes === changes)
            this.say("Saved");
        // Whether "Markdown" can be turned off now.
        if (inPlain && !leaving) {
            try {
                const fit = await this.fit(content);
                if (this.rich.hidden && this.plain.value === content && !(this.before && this.before.text === content))
                    this.lock(fit.reason ?? "");
            }
            catch {
                // It is asked again when the button is pressed.
            }
        }
        return this.changes === changes || this.store(leaving);
    }
    // overwrite saves this text in place of the one stored meanwhile.
    async overwrite() {
        try {
            const res = await request(this.url);
            if (!res.ok)
                throw new Error(await problemOf(res));
            this.saved.version = (await res.json()).version;
            this.conflict.hidden = true;
            this.changes++;
            await this.save();
        }
        catch (err) {
            this.fail(err);
        }
    }
    // reload drops this text for the one stored meanwhile.
    async reload() {
        try {
            await this.load();
            this.focus();
        }
        catch (err) {
            this.fail(err);
        }
    }
    fail(err) {
        this.problem = true;
        this.say(`Not saved: ${err.message}`);
    }
    say(text) {
        this.state.textContent = text;
        this.state.title = text;
        this.state.classList.toggle("text-red-700", this.problem);
    }
    // leaving saves at once, as the page may be gone in a moment.
    leaving() {
        if (this.changes !== this.savedChanges)
            void this.save(true);
    }
}
// request asks the app, with a body to change something. keepalive has it go on
// when the page is left.
async function request(url, body, keepalive = false) {
    try {
        return await fetch(url, body ? { method: "POST", body, keepalive } : { cache: "no-store" });
    }
    catch {
        throw new Error("Could not reach the app.");
    }
}
const problemOf = async (res) => (await res.text()).trim() || res.statusText;
// refreshed updates the page and waits for it, but not for long.
export function refreshed() {
    return new Promise((resolve) => {
        const done = () => {
            document.removeEventListener("live:refreshed", done);
            clearTimeout(timer);
            resolve();
        };
        const timer = setTimeout(done, 2000);
        document.addEventListener("live:refreshed", done);
        document.dispatchEvent(new Event("live:refresh"));
    });
}
const editors = new Map();
// editorOf returns the editor of the user memo that an event is on.
function editorOf(target) {
    const card = target instanceof Element ? target.closest("[data-user-memo]") : null;
    if (!card)
        return undefined;
    let editor = editors.get(card);
    if (!editor)
        editors.set(card, (editor = new Editor(card)));
    return editor;
}
document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element))
        return;
    if (e.target.closest("[data-user-edit]"))
        void editorOf(e.target)?.open();
    else if (e.target.closest("[data-user-view]"))
        void editorOf(e.target)?.close();
});
document.addEventListener("dblclick", (e) => {
    if (!(e.target instanceof Element) || !e.target.closest("[data-user-memo] [data-content]"))
        return;
    if (e.target.closest("a, button, img, [data-table-ruler]"))
        return;
    void editorOf(e.target)?.open();
});
// What is not saved yet is before the memo is archived, which ends all changes.
document.addEventListener("click", (e) => {
    if (e.target instanceof Element && e.target.closest("[data-user-memo] [data-archive]"))
        editorOf(e.target)?.leaving();
}, { capture: true });
// Files dropped anywhere on a user memo. Quill takes those dropped on its text.
document.addEventListener("drop", (e) => {
    const files = [...(e.dataTransfer?.files ?? [])];
    if (files.length === 0 || (e.target instanceof Element && e.target.closest(".ql-editor")))
        return;
    const editor = editorOf(e.target);
    if (!editor)
        return;
    e.preventDefault();
    void editor.open().then(() => editor.editing && editor.add(files));
});
document.addEventListener("live:refreshed", () => {
    for (const card of editors.keys())
        if (!card.isConnected)
            editors.delete(card);
});
window.addEventListener("pagehide", () => {
    for (const editor of editors.values())
        editor.leaving();
});
window.addEventListener("beforeunload", (e) => {
    // The browser asks whether to leave.
    if ([...editors.values()].some((editor) => editor.atRisk))
        e.preventDefault();
});
// A click on the background opens a menu there, with "Add Memo" (newmemo.ts) and
// "Add Note to self". It
// does not while something else is open or being written: the click then only
// closes that, or leaves it. Dragging the background pans it (live.ts).
const canvasMenu = document.getElementById("canvas-menu");
const clicked = { x: 0, y: 0 }; // where the menu was opened, in the window
let pressed;
document.addEventListener("pointerdown", (e) => {
    pressed = undefined;
    const target = e.target instanceof Element ? e.target : null;
    if (!canvasMenu || e.button !== 0 || !target?.matches("#canvas, #backdrop, #backdrop *"))
        return;
    const open = ":popover-open, #session-tip:not([hidden]), #canvas [data-maximised]";
    const writing = document.activeElement?.closest("[data-editor], input, textarea, [contenteditable=true]");
    if (document.querySelector(open) || writing || getSelection()?.isCollapsed === false)
        return;
    pressed = { x: e.clientX, y: e.clientY };
}, true);
document.addEventListener("click", (e) => {
    const from = pressed;
    pressed = undefined;
    if (!canvasMenu || !from || Math.hypot(e.clientX - from.x, e.clientY - from.y) > 4)
        return;
    Object.assign(clicked, from);
    canvasMenu.showPopover();
    canvasMenu.style.left = `${Math.max(8, Math.min(from.x, window.innerWidth - canvasMenu.offsetWidth - 8))}px`;
    canvasMenu.style.top = `${Math.max(8, Math.min(from.y, window.innerHeight - canvasMenu.offsetHeight - 8))}px`;
});
for (const type of ["wheel", "resize"])
    window.addEventListener(type, () => canvasMenu?.hidePopover(), { passive: true });
// clickedAt returns where the menu was opened, in pixels on the canvas.
export function clickedAt() {
    const view = document.querySelector("main").getBoundingClientRect();
    const canvas = document.querySelector("#canvas.canvas");
    let [x, y] = [clicked.x - view.left, clicked.y - view.top];
    if (canvas) {
        const at = canvas.getBoundingClientRect();
        const zoom = at.width / canvas.offsetWidth || 1;
        const origin = (name) => Number.parseFloat(canvas.style.getPropertyValue(name)) || 0;
        x = (clicked.x - at.left) / zoom - origin("--canvas-left");
        y = (clicked.y - at.top) / zoom - origin("--canvas-top");
    }
    return { x: Math.round(x), y: Math.round(y) };
}
// "Add Note to self" adds a user memo where the menu was opened, and opens it.
let creating = false;
document.addEventListener("click", async (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-new-user-memo]") : null;
    if (!button || creating)
        return;
    canvasMenu?.hidePopover();
    creating = true;
    try {
        const { x, y } = clickedAt();
        const res = await request(button.dataset.newUserMemo, new URLSearchParams({ x: String(x), y: String(y) }));
        if (!res.ok)
            throw new Error(await problemOf(res));
        const id = await res.text();
        // A refresh may have begun before the memo was there.
        for (let i = 0; i < 3 && !document.getElementById(id); i++)
            await refreshed();
        const card = document.getElementById(id);
        if (!card)
            return;
        card.scrollIntoView({ block: "nearest", inline: "nearest" });
        card.dispatchEvent(new Event("memo:raise", { bubbles: true }));
        await editorOf(card)?.open();
    }
    catch (err) {
        alert(`No memo was added. ${err.message}`);
    }
    finally {
        creating = false;
    }
});
