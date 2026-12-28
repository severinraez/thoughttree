// The composers: the forms to write a message to an idea or a memo. Each has a
// Quill editor, whose text is sent as Markdown together with its images and other files.
import { plainFileChip } from "./copy.js";
import { toMarkdown } from "./markdown.js";
import { resetRunner } from "./runner.js";
import { stripKeep } from "./keep.js";
import { stripTables } from "./table.js";
// Claude sees nothing more in an image with a longer edge than this.
const maxImageEdge = 1568;
// The images in the editors that are not sent yet, by their blob: URL. They
// stay here when they are deleted from an editor, as undo brings them back.
const newImages = new Map();
// The other files in the editors that are not sent yet, by key: what the text
// of the message refers to them by (message.go). They stay here like images.
const newFiles = new Map();
// imageRef returns what an editor may refer to an image by: the URL of a new
// image or the path of one that this idea has already, or "" for any other.
function imageRef(src) {
    if (newImages.has(src))
        return src;
    if (!URL.canParse(src, location.href))
        return ""; // such as the "//:0" below
    const url = new URL(src, location.href);
    const own = url.origin === location.origin && url.pathname.startsWith(location.pathname + "/images/");
    return own ? url.pathname : "";
}
// foreignImage reports whether src is an image that an editor takes in by
// uploading it again: one in a data: URL, or one of another idea of this app,
// as pasted from a memo's copy menu (see live.ts).
function foreignImage(src) {
    if (/^data:image\//i.test(src))
        return true;
    if (imageRef(src) || !URL.canParse(src, location.href))
        return false;
    const url = new URL(src, location.href);
    return url.origin === location.origin && /^\/ideas\/[^/]+\/images\/[^/]+$/.test(url.pathname);
}
Quill.register(class extends Quill.import("formats/image") {
    static create(src) {
        const img = super.create(src);
        img.draggable = false; // dropping it would add it again
        return img;
    }
    static sanitize(src) {
        return imageRef(src) || (foreignImage(src) ? src : "//:0");
    }
}, true);
// A file in the text: a chip with its name and size, and a button that takes it
// out again. Its value is the key in newFiles.
Quill.register(class extends Quill.import("blots/embed") {
    static blotName = "file";
    static className = "composer-file";
    static tagName = "SPAN";
    static create(key) {
        const node = super.create(key);
        const file = newFiles.get(key);
        node.dataset.file = key;
        const chip = document.createElement("span");
        chip.className = "memo-chip";
        const label = document.createElement("span");
        label.className = "memo-ref memo-ref-file";
        const { name, data } = file ?? { name: "file", data: new Blob() };
        label.dataset.size = fileSize(data.size);
        label.title = `${name} (${label.dataset.size})`;
        const dot = name.lastIndexOf(".");
        const cut = dot > 0 && name.length - dot <= 10 ? dot : name.length;
        for (const [part, className] of [
            [name.slice(0, cut), "memo-ref-title"],
            [name.slice(cut), "memo-ref-end"],
        ]) {
            const span = document.createElement("span");
            span.className = className;
            span.textContent = part;
            label.append(span);
        }
        const remove = document.createElement("button");
        remove.type = "button";
        remove.className = "memo-copy memo-remove";
        remove.title = `Remove ${name}`;
        remove.setAttribute("aria-label", remove.title);
        remove.dataset.removeFile = "";
        chip.append(label, remove);
        node.append(chip);
        return node;
    }
    static value(node) {
        return node.dataset.file ?? "";
    }
}, true);
// fileSize returns a size in bytes for people, like fileSize in filechip.go.
function fileSize(n) {
    const kb = 1024;
    const mb = 1024 * kb;
    if (n < kb)
        return `${n} B`;
    return n < mb - kb / 2 ? `${Math.round(n / kb)} KB` : `${(n / mb).toFixed(1)} MB`;
}
// A link to source code that is quoted or pasted, or in a saved text, gets the
// file's path again, not the URL the page has for it (sourcelink.go).
const keepFilePath = [
    "a[data-file-path]",
    (node, delta) => new Delta(delta.ops.map((op) => ({ ...op, attributes: { ...op.attributes, link: node.dataset.filePath } }))),
];
Quill.register(class extends Quill.import("formats/link") {
    static PROTOCOL_WHITELIST = ["http", "https", "mailto", "zed"]; // what the server lets through
    static sanitize(url) {
        url = url.trim();
        return super.sanitize(/^([a-z][a-z\d+.-]*:(?!\d)|[/#])/i.test(url) ? url : "https://" + url);
    }
}, true);
// Quill has the same icon for a code block as for code within a line.
Quill.import("ui/icons")["code-block"] =
    '<svg viewBox="0 0 18 18"><rect class="ql-stroke" x="2" y="3" width="14" height="12" rx="1"/>' +
        '<polyline class="ql-even ql-stroke" points="5 7 7 9 5 11"/><line class="ql-stroke" x1="9" x2="13" y1="11" y2="11"/></svg>';
const Delta = Quill.import("delta");
// Changes to Quill's key bindings. Shift+Enter does what Enter does: it also
// leaves a list, a quote or a code block from an empty line.
const bindings = {
    "list empty enter": { shiftKey: null },
    "blockquote empty enter": { shiftKey: null },
    "code exit": { shiftKey: null },
    // "1. ", "- " and "* " begin a list, but "[ ] " does not.
    "list autofill": { prefix: /^\s*?(\d+\.|-|\*)$/ },
    // Tab nests list items anywhere in their text, and otherwise leaves the
    // field, except in code.
    tab: null,
    indent: { format: ["list", "list", "list"], handler: indent("+1") },
    outdent: { format: ["list", "list", "list"], handler: indent("-1") },
    underline: { handler() { } }, // keep the browser from doing it
    // Backspace at the very start of the text ends a quote or a code block there.
    // Quill does nothing then, so such a line, as a quote leaves it, could not be
    // removed. Elsewhere Backspace joins the line to the one before, as before.
    "unformat first line": {
        key: "Backspace",
        collapsed: true,
        offset: 0,
        format: ["blockquote", "code-block"],
        handler(range) {
            if (range.index !== 0)
                return true; // on to Quill's own handling
            this.quill.formatLine(0, 1, { blockquote: null, "code-block": null }, "user");
            return false;
        },
    },
};
function indent(by) {
    return function () {
        this.quill.format("indent", by, "user");
    };
}
// The composers on the page, each with a function that pauses or resumes it.
const pausers = new Set();
// paused is whether the composers take no messages, as while the agents of the
// idea are being reset. live.ts changes it with pauseComposers.
let paused = document.querySelector("[data-resetting]") !== null;
const pausedLabel = "Paused while the agents are reset…";
// pauseComposers disables all composers, also those added later, or enables
// them again. Drafts stay.
export function pauseComposers(on) {
    if (on === paused)
        return;
    paused = on;
    for (const pause of pausers)
        pause(on);
}
// composeAll sets up the composers in root.
export function composeAll(root) {
    for (const form of root.querySelectorAll("form[data-composer]")) {
        if (form.dataset.composer === "instructions")
            composeInstructions(form);
        else
            compose(form);
    }
}
// composeInstructions sets up the editor of an idea's instructions in the
// settings (settings.html): Markdown without images, which starts
// with the stored instructions (rendered in a template[data-initial]) and is
// saved with its button or Ctrl+Enter, where Enter makes a new line. It keeps
// its text after saving, and is not paused while the agents are reset. The
// form of a card for subagents (data-card-editor) needs a text and runners, and
// closes once it is saved.
function composeInstructions(form) {
    const editor = form.querySelector("[data-editor]");
    const notice = form.querySelector("[data-notice]");
    const save = form.querySelector("button[type=submit]");
    const card = form.hasAttribute("data-card-editor");
    const label = editor.dataset.placeholder ?? "";
    const quill = new Quill(editor, {
        theme: "bubble",
        bounds: form.closest("[data-settings-scroll]") ?? document.body,
        placeholder: label,
        formats: ["bold", "italic", "code", "link", "list", "indent", "blockquote", "code-block"],
        modules: {
            toolbar: [
                ["bold", "italic", "code", "link"],
                [{ list: "bullet" }, { list: "ordered" }, "blockquote", "code-block"],
            ],
            keyboard: { bindings },
            clipboard: {
                matchers: [
                    ["img", () => (say("Images are left out of the instructions."), new Delta())],
                    keepFilePath,
                    ["script, noscript, template, title", () => new Delta()],
                ],
            },
        },
    });
    quill.root.setAttribute("role", "textbox");
    quill.root.setAttribute("aria-multiline", "true");
    quill.root.setAttribute("aria-label", card ? "Instructions for subagents" : "Instructions for the control agent");
    quill.uploader.upload = () => say("Images are left out of the instructions.");
    const initial = form.querySelector("template[data-initial]")?.innerHTML.trim() ?? "";
    if (initial)
        quill.setContents(quill.clipboard.convert({ html: initial }));
    quill.history.clear();
    const markdown = () => toMarkdown(quill.getContents().ops, () => "");
    // The runners the text is for, as sent.
    const picked = () => (new FormData(form).has("all") ? "all" : JSON.stringify(new FormData(form).getAll("runners")));
    let saved = markdown();
    let savedPicked = picked();
    const savable = () => {
        if (card && (markdown() === "" || picked() === "[]"))
            return false;
        return markdown() !== saved || picked() !== savedPicked;
    };
    function say(text, ok = false) {
        notice.textContent = text;
        notice.hidden = text === "";
        notice.toggleAttribute("data-saved", ok);
    }
    const changed = () => {
        save.disabled = !savable();
        if (!save.disabled)
            say("");
    };
    quill.on("text-change", changed);
    form.addEventListener("change", changed);
    let saving = false;
    async function send() {
        const text = markdown();
        if (saving || !savable())
            return;
        const runners = picked();
        saving = true;
        save.disabled = true;
        say("");
        try {
            const data = new FormData(form);
            data.set("text", text);
            const res = await fetch(form.action, { method: "POST", body: data }).catch(() => {
                throw new Error("Could not reach the app. The instructions were not saved.");
            });
            if (!res.ok)
                throw new Error((await res.text()).trim() || `Not saved: ${res.statusText}`);
            saved = text;
            savedPicked = runners;
            if (card)
                closeCard(form);
            else
                say("Saved.", true);
        }
        catch (err) {
            say(err.message);
        }
        finally {
            saving = false;
            save.disabled = !savable();
        }
    }
    form.addEventListener("submit", (e) => {
        e.preventDefault();
        void send();
    });
    quill.root.addEventListener("keydown", (e) => {
        if (e.key !== "Enter" || e.isComposing || !(e.ctrlKey || e.metaKey))
            return;
        e.preventDefault();
        void send();
    }, { capture: true });
}
// The cards with instructions for subagents in the settings
// (settings.html, instructions-cards). They are replaced on updates, so the
// listeners are on the document.
// openCard puts the form of a card in its place.
function openCard(card) {
    const template = card.querySelector("template[data-card-form]");
    card.querySelector("[data-card-view]").hidden = true;
    card.append(document.importNode(template.content, true));
    const form = card.querySelector("[data-card-editor]");
    // While the text is for all runners, each of them is shown as ticked. Without
    // "All runners", those chosen before are ticked again.
    const all = form.querySelector("input[type=checkbox][name=all]");
    const boxes = [...form.querySelectorAll("input[name=runners]")];
    let chosen = new Set();
    const showAll = () => {
        if (all?.checked)
            chosen = new Set(boxes.filter((box) => box.checked));
        for (const box of boxes) {
            box.disabled = all?.checked ?? false;
            box.checked = box.disabled || chosen.has(box);
        }
    };
    if (all?.checked)
        showAll();
    all?.addEventListener("change", showAll); // before the form hears of it
    composeInstructions(form);
    form.querySelector(".ql-editor")?.focus();
    form.scrollIntoView({ block: "nearest" });
}
// closeCard takes out the form of a card. The refresh brings what is stored,
// also what changed elsewhere while the form was open.
function closeCard(form) {
    const card = form.closest("[data-card]");
    form.remove();
    card.querySelector("[data-card-view]").hidden = false;
    card.querySelector("[data-card-edit]").focus({ preventScroll: true });
    document.dispatchEvent(new Event("live:refresh"));
}
// deleteCard deletes the instructions whose form is open.
async function deleteCard(form) {
    if (!confirm("Delete these instructions? Subagents that know them are told with their next message."))
        return;
    let problem = "";
    try {
        const res = await fetch(`${form.action}/delete`, { method: "POST" });
        if (!res.ok)
            problem = (await res.text()).trim() || res.statusText;
    }
    catch {
        problem = "Could not reach the app. The instructions were not deleted.";
    }
    if (!problem)
        return closeCard(form);
    const notice = form.querySelector("[data-notice]");
    notice.textContent = problem;
    notice.hidden = false;
}
document.addEventListener("click", (e) => {
    if (!(e.target instanceof Element))
        return;
    const card = e.target.closest("[data-card]");
    if (!card)
        return;
    const form = card.querySelector("[data-card-editor]");
    if (e.target.closest("[data-card-edit]"))
        openCard(card);
    else if (form && e.target.closest("[data-card-cancel]"))
        closeCard(form);
    else if (form && e.target.closest("[data-card-delete]"))
        void deleteCard(form);
});
// Whether the mouse, a finger or a pen is down, and what waits for its release.
// A press elsewhere takes the focus from a composer. If that made the composer
// lower at once, the text of the memo could move under the pointer, and the
// click would miss a link in it.
let pressed = false;
const afterPress = new Set();
window.addEventListener("pointerdown", () => (pressed = true), true);
for (const type of ["pointerup", "pointercancel"]) {
    window.addEventListener(type, () => {
        pressed = false;
        // After the click, which comes next.
        setTimeout(() => {
            const waiting = [...afterPress];
            afterPress.clear();
            for (const f of waiting)
                f();
        });
    }, true);
}
// compose sets up a composer. Its form has data-composer="message", where
// Enter sends, or "idea", where Enter makes a new line and sending goes on to
// the new idea.
function compose(form) {
    const editor = form.querySelector("[data-editor]");
    const notice = form.querySelector("[data-notice]");
    const picker = form.querySelector("input[type=file]");
    // What the server takes: the template has it from the Go code.
    const limits = {
        types: (picker.dataset.imageTypes ?? "").split(","),
        imageSize: Number(picker.dataset.maxImageSize),
        files: Number(picker.dataset.maxFiles),
        fileSize: Number(picker.dataset.maxFileSize),
    };
    const startsIdea = form.dataset.composer === "idea";
    const label = editor.dataset.placeholder ?? "";
    const quill = new Quill(editor, {
        theme: "bubble",
        bounds: form.closest("main") ?? document.body, // keeps the toolbar in view
        placeholder: label,
        formats: ["bold", "italic", "code", "link", "list", "indent", "blockquote", "code-block", "image", "file"],
        modules: {
            toolbar: [
                ["bold", "italic", "code", "link"],
                [{ list: "bullet" }, { list: "ordered" }, "blockquote", "code-block"],
            ],
            keyboard: { bindings },
            clipboard: {
                matchers: [
                    ["img", keepImage],
                    // A copied chip is the same file again, unless it is from another page.
                    [".composer-file", (node, delta) => (newFiles.has(node.dataset.file ?? "") ? delta : new Delta())],
                    keepFilePath,
                    ["script, noscript, template, title", () => new Delta()],
                ],
            },
        },
    });
    quill.root.setAttribute("role", "textbox");
    quill.root.setAttribute("aria-multiline", "true");
    quill.root.setAttribute("aria-label", label);
    for (const button of editor.querySelectorAll(".ql-toolbar button")) {
        button.setAttribute("title", button.getAttribute("aria-label") ?? "");
    }
    // Quill places the toolbar with distances in the window, which are not those
    // within the editor when the canvas is zoomed. This does the same as its own
    // version, at any zoom: below the selected text, or above it if there is no
    // room, and within the bounds.
    const tooltip = quill.theme.tooltip;
    tooltip.position = (text) => {
        const { root } = tooltip;
        const bounds = tooltip.boundsContainer.getBoundingClientRect();
        const scale = editor.getBoundingClientRect().width / editor.offsetWidth || 1;
        const left = (text.left + text.width / 2) / scale - root.offsetWidth / 2;
        const top = text.bottom / scale + quill.root.scrollTop;
        root.style.left = `${left}px`;
        root.style.top = `${top}px`;
        root.classList.remove("ql-flip");
        const at = root.getBoundingClientRect();
        let shift = Math.min(0, bounds.right - at.right);
        shift = Math.max(shift, bounds.left - at.left) / scale;
        root.style.left = `${left + shift}px`;
        if (at.bottom > bounds.bottom) {
            root.style.top = `${top - (text.bottom - text.top + at.height) / scale}px`;
            root.classList.add("ql-flip");
        }
        const arrow = root.querySelector(".ql-tooltip-arrow");
        arrow.style.marginLeft = "";
        if (shift !== 0)
            arrow.style.marginLeft = `${-shift - arrow.offsetWidth / 2}px`;
        return shift;
    };
    // Escape in the field for a link's address goes back to the text. In Quill
    // nothing has the focus then.
    tooltip.cancel = () => {
        tooltip.show();
        quill.focus({ preventScroll: true });
    };
    // Quill scrolls to the cursor by distances in the window too, which is wrong
    // for the editor when the canvas is zoomed. So scroll the editor here, by as
    // little as needed, and leave what is around it to Quill.
    const scrollRectIntoView = quill.scrollRectIntoView.bind(quill);
    quill.scrollRectIntoView = ({ left, right, top, bottom }) => {
        const { root } = quill;
        const view = root.getBoundingClientRect();
        const scale = view.height / root.offsetHeight || 1;
        const above = top - view.top;
        const below = bottom - view.bottom;
        const before = root.scrollTop;
        if (above < 0 && below < 0)
            root.scrollTop += above / scale;
        else if (above > 0 && below > 0)
            root.scrollTop += Math.min(above, below) / scale;
        const moved = (root.scrollTop - before) * scale;
        scrollRectIntoView({ left, right, top: top - moved, bottom: bottom - moved });
    };
    // The buttons that send work only when there is something to send. The one
    // that opens the menu also does when that has quick replies.
    const sendButtons = form.querySelectorAll("[data-send]");
    function offerSending() {
        const empty = quill.getLength() <= 1;
        const replies = form.querySelector("[data-reply]") !== null;
        for (const button of sendButtons) {
            button.disabled = paused || (empty && !(replies && button.hasAttribute("data-send-toggle")));
        }
    }
    offerSending();
    // The replies are live, so an update may have brought or removed them.
    document.addEventListener("live:refreshed", offerSending);
    // pause makes the editor read-only and keeps it from sending, or undoes that.
    const pick = form.querySelector("[data-pick]");
    function pause(on) {
        form.toggleAttribute("data-paused", on);
        quill.enable(!on && !sending);
        quill.root.dataset.placeholder = on ? pausedLabel : label;
        pick.disabled = on;
        offerSending();
    }
    pausers.add(pause);
    function say(text) {
        notice.textContent = text;
        notice.hidden = text === "";
    }
    // keepImage leaves images from elsewhere out of pasted HTML: agents could
    // not see them. Images of this app and those in data: URLs stay; adopt
    // uploads the latter again.
    function keepImage(img, delta) {
        const src = img.getAttribute("src") ?? "";
        if (imageRef(src) || foreignImage(src))
            return delta;
        say("Images in pasted text are left out. Copy an image by itself to add it.");
        return new Delta();
    }
    // adopt makes the images that foreignImage reports into new images of the
    // message, as if they were added as files, and puts them in their place.
    // Until then the editor shows them from where they are. Each is fetched once,
    // also when undo brings it back.
    const adopted = new Map(); // blob: URL by src; null if it failed
    function adopt() {
        const found = new Set();
        for (const op of quill.getContents().ops) {
            const src = typeof op.insert === "object" ? op.insert.image : undefined;
            if (typeof src === "string" && foreignImage(src))
                found.add(src);
        }
        for (const src of found) {
            let done = adopted.get(src);
            if (!done) {
                done = take(src);
                adopted.set(src, done);
            }
            const replaced = done.then((url) => replaceImage(src, url));
            adding = adding.then(() => replaced);
        }
    }
    // Marks the form while it holds something unsent, also just an image.
    quill.on("text-change", () => {
        form.toggleAttribute("data-draft", quill.getLength() > 1);
        offerSending();
        stack();
    });
    // stack gives the text a line of its own, with the runner select and the
    // buttons below it, once the text has the focus, until the focus leaves the
    // form; and while there is a draft. Otherwise they are all on one line. The
    // focus on the select or a button alone doesn't do it: they may move, and the
    // press that brought the focus would miss them. The form of the session bar,
    // which is as wide as its field, keeps its width: a minimum in percent
    // doesn't count for that.
    const controls = form.querySelector("[data-controls]");
    let stacked = false;
    function stack() {
        if (startsIdea)
            return;
        // Also while the window is in the background: the focus comes back then.
        const active = document.activeElement;
        const on = form.hasAttribute("data-draft") || editor.contains(active) || (stacked && form.contains(active));
        if (on === stacked)
            return;
        if (!on && pressed) {
            afterPress.add(stack);
            return;
        }
        stacked = on;
        editor.parentElement.classList.toggle("flex-wrap", on);
        controls.classList.toggle("flex-wrap-reverse", on);
        editor.style.minWidth = on ? "100%" : "";
    }
    form.addEventListener("focusin", stack);
    form.addEventListener("focusout", (e) => {
        if (!(e.relatedTarget instanceof Node && form.contains(e.relatedTarget)))
            stack();
    });
    quill.on("text-change", (_change, _old, source) => {
        if (source === "user")
            adopt();
    });
    async function take(src) {
        try {
            const res = await fetch(src).catch(() => {
                throw new Error("A pasted image was not added: it could not be fetched.");
            });
            if (!res.ok)
                throw new Error(`A pasted image was not added: ${res.status} ${res.statusText}.`);
            const blob = await res.blob();
            const image = await prepare(new File([blob], "A pasted image", { type: blob.type }), limits);
            const url = URL.createObjectURL(image);
            newImages.set(url, image);
            return url;
        }
        catch (err) {
            say(err.message);
            return null;
        }
    }
    // replaceImage puts url in the place of each image src, or removes them for
    // null. It goes around the undo history: the images have the same length,
    // so the history still fits, and adopt replaces any that undo brings back.
    function replaceImage(src, url) {
        const change = new Delta();
        let found = false;
        for (const op of quill.getContents().ops) {
            if (typeof op.insert === "object" && op.insert.image === src) {
                found = true;
                change.delete(1);
                if (url)
                    change.insert({ image: url }, op.attributes);
            }
            else {
                change.retain(typeof op.insert === "string" ? op.insert.length : 1);
            }
        }
        if (found)
            quill.updateContents(change, "silent");
    }
    // Files are added one after the other: images as images, any other file as a
    // chip. Sending waits for them.
    let adding = Promise.resolve();
    function add(range, files) {
        if (paused)
            return;
        const all = [...files]; // the browser may empty the list
        if (all.length === 0)
            return;
        say("");
        if (range.length > 0)
            quill.updateContents(new Delta().retain(range.index).delete(range.length), "user");
        // Where the next file goes, whatever is typed in the meantime.
        let at = range.index;
        const follow = (change) => (at = change.transformPosition(at));
        quill.on("text-change", follow);
        adding = adding.then(async () => {
            for (const file of all) {
                try {
                    if (limits.types.includes(file.type)) {
                        const image = await prepare(file, limits);
                        const url = URL.createObjectURL(image);
                        newImages.set(url, image);
                        insertEmbed(at, { image: url }, { alt: file.name.replace(/\.\w+$/, "") });
                    }
                    else {
                        const data = await copyFile(file, limits);
                        const key = "file:" + randomHex(16);
                        newFiles.set(key, { name: file.name, data });
                        insertEmbed(at, { file: key });
                    }
                }
                catch (err) {
                    say(err.message);
                }
            }
            quill.off("text-change", follow);
            if (!quill.hasFocus())
                quill.setSelection(at);
        });
    }
    // insertEmbed puts an image or a file into the text. A file gets spaces
    // around it, as it is part of a sentence.
    function insertEmbed(at, embed, attributes) {
        const change = new Delta().retain(at);
        // A code block cannot have either, so end it before and go on after it.
        const code = quill.getFormat(at)["code-block"];
        if (code)
            change.insert("\n", { "code-block": code });
        if ("file" in embed && !code && at > 0 && !/\s/.test(quill.getText(at - 1, 1)))
            change.insert(" ");
        change.insert(embed, attributes);
        if ("file" in embed && !code)
            change.insert(" ");
        if (code)
            change.insert("\n");
        const cursor = quill.getSelection();
        // A step of its own for undo, which otherwise takes back all that is done
        // within a second.
        quill.history.cutoff();
        quill.updateContents(change, "user");
        quill.history.cutoff();
        if (cursor?.index === at)
            quill.setSelection(change.transformPosition(at));
    }
    // Quill calls this for files that are pasted or dropped. Its own version
    // skips files of other types without a word.
    quill.uploader.upload = add;
    pick.addEventListener("click", () => picker.click());
    picker.addEventListener("change", () => {
        add(quill.getSelection(true), picker.files ?? []);
        picker.value = "";
    });
    // The select and the buttons are part of the field, so a press between them
    // goes to the text, as anywhere else in a field.
    editor.parentElement.addEventListener("mousedown", (e) => {
        if (e.button !== 0 || !(e.target instanceof Element))
            return;
        if (e.target.closest("[data-editor], button, select, [popover]"))
            return;
        e.preventDefault(); // it would take the focus away again
        if (!paused && !sending)
            quill.focus({ preventScroll: true });
    });
    // The × of a file. Undo brings it back.
    quill.root.addEventListener("click", (e) => {
        const button = e.target instanceof Element ? e.target.closest("[data-remove-file]") : null;
        const chip = button?.closest(".composer-file");
        const blot = chip && Quill.find(chip);
        if (!blot || paused || sending)
            return;
        quill.history.cutoff();
        quill.updateContents(new Delta().retain(quill.getIndex(blot)).delete(1), "user");
        quill.history.cutoff();
    });
    // Files dropped on the memo, but not on the text: they go to the cursor, or
    // to the end if there is none.
    adders.set(form, (files) => {
        if (!sending)
            add(quill.getSelection() ?? { index: quill.getLength() - 1, length: 0 }, files);
    });
    // unlock makes the editor editable again after sending, and puts the cursor
    // back if it was there and the user has not gone elsewhere. It does not scroll
    // to the cursor, as the canvas must stay where it is.
    function unlock(selection) {
        quill.enable(!paused);
        if (paused)
            return;
        const active = document.activeElement;
        if (!selection || (active && active !== document.body && !form.contains(active)))
            return;
        quill.focus({ preventScroll: true });
        quill.setSelection(selection.index, selection.length, "silent");
    }
    // tell lets live.ts know about a message, which it looks out for on the page.
    function tell(what) {
        form.dispatchEvent(new Event(`composer:${what}`, { bubbles: true }));
    }
    let sending = false;
    // send sends the draft as if submitter, a button of the form, was pressed:
    // the one of "Hand over first" has a name and a value, which go along. With a
    // quick reply, it sends that instead; if that fails, the reply becomes the
    // draft.
    async function send(submitter = null, reply = "") {
        if (sending || paused)
            return;
        sending = true;
        const selection = quill.getSelection();
        try {
            await adding;
            const data = new FormData(form, submitter);
            const names = new Map(); // form field by URL
            const files = new Set();
            const image = (src) => {
                const image = newImages.get(src);
                if (!image)
                    return imageRef(src);
                let name = names.get(src);
                if (!name) {
                    name = "attachment:" + randomHex(16);
                    names.set(src, name);
                    data.set(name, image);
                }
                return name;
            };
            const ops = reply ? [{ insert: reply + "\n" }] : quill.getContents().ops;
            const text = toMarkdown(ops, image, (key) => {
                const file = newFiles.get(key);
                if (!file)
                    return null;
                files.add(key);
                data.set(key, file.data, file.name);
                return { url: key, name: file.name };
            });
            if (text === "")
                return;
            if (names.size + files.size > limits.files)
                throw new Error(`A message may have ${limits.files} images and files.`);
            data.set("text", text);
            say("");
            quill.enable(false);
            tell("sending");
            let res;
            try {
                res = await fetch(form.action, { method: "POST", body: data }).catch(() => {
                    throw new Error("Could not reach the app. Your message was not sent.");
                });
                // After a redirect the idea exists, even if its page cannot be shown.
                if (!res.ok && !res.redirected)
                    throw new Error((await res.text()).trim() || `Not sent: ${res.statusText}`);
            }
            catch (err) {
                tell("failed");
                throw err;
            }
            quill.setContents(new Delta());
            quill.history.clear();
            // The idea composer's runner is for this one message; a memo's stays as
            // chosen.
            for (const el of form.elements) {
                if (el instanceof HTMLSelectElement && el.hasAttribute("data-once"))
                    resetRunner(el); // back to its preset
            }
            if (startsIdea)
                location.assign(res.url); // where the server redirected to
            unlock(selection && { index: 0, length: 0 });
        }
        catch (err) {
            say(err.message);
            unlock(selection);
            if (reply)
                append(reply);
        }
        finally {
            sending = false;
        }
    }
    form.addEventListener("submit", (e) => {
        e.preventDefault();
        // Back to the text, where the cursor was before the button was pressed.
        openSendMenu()?.hidePopover();
        if (!startsIdea)
            quill.focus({ preventScroll: true });
        void send(e.submitter);
    });
    // The quick replies in the menu. Without a draft, a click sends the reply.
    // With one it only adds it, as it does with Alt, and the user goes on writing.
    form.addEventListener("click", (e) => {
        const button = e.target instanceof Element ? e.target.closest("[data-reply]") : null;
        if (!button)
            return;
        openSendMenu()?.hidePopover(); // so that a double click can't send it twice
        if (paused || sending)
            return;
        const reply = button.dataset.reply;
        if (!e.altKey && !form.hasAttribute("data-draft")) {
            void send(null, reply);
            return;
        }
        append(reply);
        quill.focus({ preventScroll: true });
        quill.setSelection(quill.getLength() - 1, 0, "silent");
        quill.root.scrollTop = quill.root.scrollHeight;
    });
    // append adds plain text to the draft, on a line of its own at the end.
    function append(text) {
        const end = quill.getLength() - 1; // before the "\n" that ends the last line
        const [last] = quill.getLine(end);
        const change = new Delta().retain(end);
        if (last && last.length() > 1)
            change.insert("\n", lineFormat(quill.getFormat(end)));
        change.insert(text);
        change.retain(1, { blockquote: null, list: null, indent: null, "code-block": null });
        quill.history.cutoff(); // a step of its own for undo
        quill.updateContents(change, "user");
        quill.history.cutoff();
    }
    const handover = form.querySelector("button[name=handover]");
    quill.root.addEventListener("keydown", (e) => {
        // 229: Safari reports the Enter that ends a composition like this.
        if (e.key !== "Enter" || e.isComposing || e.keyCode === 229)
            return;
        if (!e.ctrlKey && !e.metaKey && (startsIdea || e.shiftKey))
            return;
        e.preventDefault();
        void send(e.altKey && !e.ctrlKey && !e.metaKey ? handover : null);
    }, { capture: true });
    // quote adds a part of the memo, given as HTML, as a quote at the end of the
    // draft, and puts the cursor on a line of its own after it.
    quoters.set(form, (html) => {
        if (paused || sending)
            return;
        const lines = quoteLines(quill.clipboard.convert({ html }));
        if (lines.length === 0)
            return;
        const end = quill.getLength() - 1; // before the "\n" that ends the last line
        const [last] = quill.getLine(end);
        const empty = !last || last.length() <= 1;
        const change = new Delta().retain(end);
        // End the last line where it is not empty, and keep it apart from a quote
        // before it, which it would otherwise continue.
        if (!empty)
            change.insert("\n", lineFormat(quill.getFormat(end)));
        const above = empty ? (end > 0 ? quill.getFormat(end - 1) : {}) : quill.getFormat(end);
        if (above.blockquote)
            change.insert("\n");
        for (const ops of lines) {
            for (const op of ops)
                change.insert(op.insert, op.attributes);
            change.insert("\n", { blockquote: true });
        }
        change.retain(1, { blockquote: null, list: null, indent: null, "code-block": null });
        quill.history.cutoff(); // a step of its own for undo
        quill.updateContents(change, "user");
        quill.history.cutoff();
        // Not scrolled by Quill, which would scroll the canvas by distances in the
        // window; see scrollRectIntoView above.
        quill.focus({ preventScroll: true });
        quill.setSelection(quill.getLength() - 1, 0, "silent");
        quill.root.scrollTop = quill.root.scrollHeight;
        form.scrollIntoView({ block: "nearest", inline: "nearest" });
    });
    if (paused)
        pause(true);
    if (startsIdea)
        quill.focus();
}
// The menu next to a send button. It is a popover: the browser opens it from
// its button, and closes it on a click elsewhere. It stands above the field, so
// that the draft stays in view, or below it if there is no room, and closes
// when the button may move away.
const openSendMenu = () => document.querySelector("[data-send-menu]:popover-open");
// toggle comes after the menu is shown, but before it is painted. It doesn't
// bubble, so this listens on the way down.
document.addEventListener("toggle", () => {
    const menu = openSendMenu();
    const at = menu?.parentElement?.getBoundingClientRect();
    const field = menu?.closest("form")?.querySelector(".composer")?.getBoundingClientRect();
    if (!menu || !at || !field)
        return;
    const above = field.top - menu.offsetHeight - 6;
    menu.style.left = `${Math.max(8, Math.min(at.right, window.innerWidth - 8) - menu.offsetWidth)}px`;
    menu.style.top = `${above >= 8 ? above : field.bottom + 6}px`;
}, true);
window.addEventListener("wheel", (e) => {
    const menu = openSendMenu();
    if (!(e.target instanceof Node && menu?.contains(e.target)))
        menu?.hidePopover(); // its replies may scroll
}, { capture: true, passive: true });
window.addEventListener("resize", () => openSendMenu()?.hidePopover());
window.addEventListener("keydown", (e) => {
    const menu = openSendMenu();
    if (!menu || e.isComposing)
        return;
    if (e.key === "Escape") {
        // Only the menu: Escape would also shrink a maximised memo.
        menu.hidePopover();
    }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        const items = [...menu.querySelectorAll("[role=menuitem]:enabled")];
        const at = items.indexOf(document.activeElement); // -1 if none is chosen yet
        items[e.key === "ArrowDown" ? (at + 1) % items.length : (Math.max(at, 0) + items.length - 1) % items.length]?.focus();
    }
    else {
        return;
    }
    e.preventDefault();
    e.stopPropagation();
}, { capture: true });
// lineFormat returns the formats of a whole line among formats.
function lineFormat(formats) {
    const names = ["blockquote", "list", "indent", "code-block"];
    return Object.fromEntries(Object.entries(formats).filter(([name]) => names.includes(name)));
}
// The function that quotes into a composer, by its form.
const quoters = new WeakMap();
// The function that adds files to a composer, by its form.
const adders = new WeakMap();
// quoteLines returns the lines of a quote, without their line formats and
// without empty lines. The text of a code block becomes code.
function quoteLines(delta) {
    const lines = [];
    let line = [];
    let text = "";
    for (const { insert, attributes } of delta.ops) {
        if (typeof insert !== "string") {
            if (insert)
                line.push({ insert, attributes });
            continue;
        }
        insert.split("\n").forEach((part, i) => {
            if (i > 0) {
                if (attributes?.["code-block"]) {
                    for (const op of line)
                        if (typeof op.insert === "string")
                            op.attributes = { code: true };
                }
                if (text.trim() !== "" || line.some((op) => typeof op.insert !== "string"))
                    lines.push(line);
                line = [];
                text = "";
            }
            if (part) {
                line.push({ insert: part, attributes });
                text += part;
            }
        });
    }
    if (text.trim() !== "" || line.some((op) => typeof op.insert !== "string"))
        lines.push(line);
    return lines;
}
// quoteHTML returns what is in the range, a part of a memo, as HTML to quote.
function quoteHTML(range) {
    const div = document.createElement("div");
    div.append(range.cloneContents());
    stripTables(div);
    stripKeep(div);
    for (const button of div.querySelectorAll("[data-reply-question]"))
        button.remove();
    // The chip of a memo or a chapter is quoted as a link with the memo's ID,
    // for the agents, which is a chip again in the message (memoref.go).
    // That of a file becomes a link to the file again.
    for (const chip of div.querySelectorAll(".memo-chip")) {
        if (plainFileChip(chip))
            continue;
        const ref = chip.querySelector(".memo-ref");
        const id = chip.querySelector("[data-copy-memo]")?.dataset.copyMemo;
        const link = document.createElement("a");
        link.setAttribute("href", ref?.dataset.toChapter ? ref.getAttribute("href") : `#${id ?? ""}`);
        link.textContent = ref?.textContent?.trim() || (id ?? "");
        if (ref?.dataset.toChapter || id)
            chip.replaceWith(link);
    }
    return div.innerHTML;
}
// The button to quote what is selected in a memo, which shows next to the
// selection; see idea.html. The selection may be anywhere in the memo's body
// (data-quotable), and goes to the composer of the memo.
(() => {
    const button = document.querySelector("#quote-selection");
    if (!button)
        return;
    let pressed = false; // while the pointer is down, the selection is still being made
    let target = null;
    // quotable returns the composer that the selection may be quoted into, and
    // the range, or null.
    function quotable() {
        const selection = document.getSelection();
        if (!selection || selection.isCollapsed || selection.rangeCount === 0)
            return null;
        const range = selection.getRangeAt(0);
        const at = (node) => (node instanceof Element ? node : node.parentElement)?.closest("[data-quotable]");
        const body = at(range.startContainer);
        if (!body || body !== at(range.endContainer) || selection.toString().trim() === "")
            return null;
        const form = body.closest("[data-memo]")?.querySelector("form[data-composer]");
        return form ? { form, range } : null;
    }
    function update() {
        const found = pressed ? null : quotable();
        const rects = found ? [...found.range.getClientRects()].filter((r) => r.width > 0 || r.height > 0) : [];
        if (!found || rects.length === 0) {
            button.hidden = true;
            target = null;
            return;
        }
        target = { form: found.form, html: quoteHTML(found.range) };
        button.hidden = false;
        // Below the end of the selection, or above its start if there is no room.
        const first = rects[0];
        const last = rects[rects.length - 1];
        const { offsetWidth: w, offsetHeight: h } = button;
        let top = last.bottom + 6;
        if (top + h > innerHeight - 4)
            top = first.top - h - 6;
        const left = Math.min(Math.max(4, last.right - w / 2), innerWidth - w - 4);
        button.style.left = `${left}px`;
        button.style.top = `${Math.min(Math.max(4, top), innerHeight - h - 4)}px`;
    }
    document.addEventListener("selectionchange", update);
    document.addEventListener("pointerdown", (e) => {
        // The target may be the icon in the button.
        if ((e.target instanceof Node && button.contains(e.target)) || !e.isPrimary)
            return;
        pressed = true;
        update();
    });
    document.addEventListener("pointerup", () => {
        if (!pressed)
            return;
        pressed = false;
        setTimeout(update); // after the browser has settled the selection
    });
    document.addEventListener("pointercancel", () => (pressed = false));
    document.addEventListener("scroll", update, { capture: true, passive: true });
    window.addEventListener("resize", update);
    document.addEventListener("live:refreshed", update);
    // Pressing the button must not lose the selection.
    button.addEventListener("pointerdown", (e) => e.preventDefault());
    button.addEventListener("mousedown", (e) => e.preventDefault());
    button.addEventListener("click", () => {
        if (!target)
            return;
        const { form, html } = target;
        button.hidden = true;
        target = null;
        quoters.get(form)?.(html);
    });
})();
// The button below each of an agent's questions quotes the question, as if all of
// it were selected and quoted with the button above.
document.addEventListener("click", (e) => {
    const button = e.target instanceof Element ? e.target.closest("[data-reply-question]") : null;
    const text = button?.closest("[data-question]")?.querySelector("[data-question-text]");
    const form = button?.closest("[data-memo]")?.querySelector("form[data-composer]");
    if (!text || !form)
        return;
    const range = document.createRange();
    range.selectNodeContents(text);
    quoters.get(form)?.(quoteHTML(range));
});
// copyFile returns a copy of a file, as the file may be gone or changed when
// the message is sent.
async function copyFile(file, limits) {
    if (file.size > limits.fileSize) {
        throw new Error(`${file.name} was not added: it is larger than ${limits.fileSize / 1024 / 1024} MB.`);
    }
    const data = await file.arrayBuffer().catch(() => {
        throw new Error(`${file.name} was not added: it could not be read. Folders can't be added.`);
    });
    return new Blob([data], { type: file.type });
}
// prepare returns the image to send for a file: a smaller version if it is
// larger than needed. GIFs are left alone, as they may be animated.
async function prepare(file, limits) {
    if (!limits.types.includes(file.type)) {
        throw new Error(`${file.name} was not added: only PNG, JPEG, GIF and WebP images can be.`);
    }
    const bitmap = await createImageBitmap(file).catch(() => {
        throw new Error(`${file.name} was not added: it could not be read as an image.`);
    });
    const scale = Math.min(1, maxImageEdge / Math.max(bitmap.width, bitmap.height));
    let image;
    if (file.type !== "image/gif" && (scale < 1 || file.size > limits.imageSize)) {
        const canvas = document.createElement("canvas");
        canvas.width = Math.max(1, Math.round(bitmap.width * scale));
        canvas.height = Math.max(1, Math.round(bitmap.height * scale));
        const context = canvas.getContext("2d");
        context.imageSmoothingQuality = "high";
        context.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
        const encode = (type) => new Promise((resolve) => canvas.toBlob(resolve, type, 0.9));
        image = await encode(file.type);
        if (!image || image.size > limits.imageSize)
            image = await encode("image/webp");
    }
    else {
        // A copy, as the file may be gone when the message is sent.
        image = new Blob([await file.arrayBuffer()], { type: file.type });
    }
    bitmap.close();
    if (!image || image.size > limits.imageSize) {
        throw new Error(`${file.name} was not added: it is larger than ${limits.imageSize / 1024 / 1024} MB.`);
    }
    return image;
}
// randomHex returns n random bytes as hex digits. (crypto.randomUUID needs
// HTTPS or localhost.)
function randomHex(n) {
    const bytes = crypto.getRandomValues(new Uint8Array(n));
    return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}
composeAll(document);
// A file dropped on a memo, next to its editor, is added to its message.
document.addEventListener("drop", (e) => {
    const files = e.dataTransfer?.files;
    if (e.defaultPrevented || !files?.length || !(e.target instanceof Element))
        return;
    const form = e.target.closest("[data-memo]")?.querySelector(":scope > form[data-composer]");
    if (!form)
        return;
    e.preventDefault();
    adders.get(form)?.(files);
});
// A file dropped elsewhere would replace the page and lose the drafts.
for (const type of ["dragover", "drop"]) {
    document.addEventListener(type, (e) => {
        if (!e.defaultPrevented && e.dataTransfer?.types.includes("Files"))
            e.preventDefault();
    });
}
