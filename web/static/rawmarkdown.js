// Markdown that the user writes or pastes as plain characters into Quill, such
// as "## Costs", and that Quill can't show. usermemo.ts then goes on with the
// text as Markdown, where these characters have to count.
import { toMarkdown } from "./markdown.js";
function linesOf(ops) {
    const lines = [];
    let line = { ops: [], format: {}, text: "" };
    for (const { insert, attributes } of ops) {
        if (typeof insert !== "string") {
            line.ops.push({ insert, attributes });
            line.text += "\ufffc";
            continue;
        }
        insert.split("\n").forEach((text, i) => {
            if (i > 0) {
                line.format = attributes ?? {};
                lines.push(line);
                line = { ops: [], format: {}, text: "" };
            }
            if (text)
                line.ops.push({ insert: text, attributes });
            line.text += text;
        });
    }
    if (line.ops.length > 0)
        lines.push(line);
    return lines;
}
const delimiterRow = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
const isTable = (line) => line.includes("|") && delimiterRow.test(line);
const special = [
    /^#{1,6}\s/, // a heading
    /^(```|~~~)/, // a code block or a diagram
    /^(-\s*){3,}$|^(\*\s*){3,}$|^(_\s*){3,}$/, // a line
    /^([-*+]\s+|\d+[.)]\s+)?\[[ xX]\]\s/, // a checklist
    /~~\S(.*\S)?~~/, // strikethrough
];
// specials returns the numbers of the lines with Markdown that Quill can't show.
function specials(texts) {
    const found = new Set();
    texts.forEach((text, i) => {
        if (special.some((s) => s.test(text)))
            found.add(i);
        if (!isTable(text))
            return;
        // With the row above, the head, and those below.
        found.add(i);
        if (texts[i - 1]?.includes("|"))
            found.add(i - 1);
        for (let j = i + 1; texts[j]?.includes("|"); j++)
            found.add(j);
    });
    return found;
}
// countSpecials returns how many lines of a document have such Markdown.
export function countSpecials(ops) {
    return specials(linesOf(ops).map((line) => line.text)).size;
}
// hasSpecials reports whether a plain text has such Markdown.
export function hasSpecials(text) {
    return specials(text.split("\n")).size > 0;
}
// What must come through toMarkdown as it is goes through it as characters of
// the private use area, which mean nothing to it.
const shift = 0xe100;
const cursor = "\ue001";
const hide = (text) => text.replace(/[\n -/:-@[-`{-~]/g, (c) => String.fromCharCode(shift + c.charCodeAt(0)));
const unhide = (text) => text
    .replace(/&#(\d+);/g, (ref, n) => (Number(n) >= shift && Number(n) < shift + 128 ? String.fromCharCode(Number(n)) : ref))
    .replace(/[\ue100-\ue17f]/g, (c) => String.fromCharCode(c.charCodeAt(0) - shift));
// withRaw returns the document as Markdown in which the lines with Markdown that
// Quill can't show count as such, and where the cursor at index is in it.
export function withRaw(ops, index, imageURL) {
    const lines = linesOf(ops);
    const raw = specials(lines.map((line) => line.text));
    // Mark where the cursor is.
    let at = Math.max(0, index);
    for (const line of lines) {
        if (at > line.text.length) {
            at -= line.text.length + 1;
            continue;
        }
        const marked = [];
        for (const op of line.ops) {
            const length = typeof op.insert === "string" ? op.insert.length : 1;
            if (at >= 0 && at < length && typeof op.insert === "string") {
                marked.push({ ...op, insert: op.insert.slice(0, at) + cursor + op.insert.slice(at) });
                at = -1;
            }
            else {
                marked.push(op);
                if (at >= 0)
                    at -= length;
            }
        }
        if (at >= 0)
            marked.push({ insert: cursor });
        line.ops = marked;
        break;
    }
    const out = [];
    const isPlain = (line) => line !== undefined && !line.format.list && !line.format.blockquote;
    lines.forEach((line, i) => {
        const isRaw = raw.has(i);
        for (const op of line.ops)
            out.push(isRaw && typeof op.insert === "string" ? { ...op, insert: hide(op.insert) } : op);
        const next = lines[i + 1];
        if (isPlain(line) && isPlain(next) && isRaw && raw.has(i + 1)) {
            out.push({ insert: hide("\n") }); // the rows of a table, without a blank line
            return;
        }
        out.push({ insert: "\n", attributes: line.format });
        // A blank line keeps a heading or a table apart from the text around it.
        if (isPlain(line) && isPlain(next) && isRaw !== raw.has(i + 1))
            out.push({ insert: "\n" });
    });
    const text = unhide(toMarkdown(out, imageURL));
    const where = text.indexOf(cursor);
    return { text: text.replace(cursor, ""), cursor: where < 0 ? text.length : where };
}
