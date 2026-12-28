// The wallpaper in the settings (settings.html, "Wallpaper"): choosing one, its
// scaling, how bright it is, uploading an image and deleting one. Each is saved at once;
// the update that follows redraws the form and what is behind the memos. The
// form is replaced on updates, so the listeners are on the chapter.
//
// hold stops the live updates until the function it returns is called.
export function startWallpaper(hold) {
    const chapter = document.querySelector('[data-settings-chapter="Wallpaper"]');
    const notice = document.getElementById("settings-wallpaper-notice");
    if (!chapter || !notice)
        return;
    const formOf = () => chapter.querySelector("form");
    function say(text) {
        notice.textContent = text;
        notice.hidden = text === "";
    }
    // post reports whether it worked, and says why if not.
    async function post(url, body) {
        say("");
        try {
            const res = await fetch(url, { method: "POST", body });
            if (res.ok)
                return true;
            say((await res.text()).trim() || `Not saved: ${res.statusText}`);
        }
        catch {
            say("Could not reach the app. The change was not saved.");
        }
        return false;
    }
    async function upload(files) {
        const file = files?.[0];
        if (!file)
            return;
        // The app checks the size too, but a browser may not show its answer if it
        // refuses the image before it has all of it. The type is left to the app,
        // which goes by the content: file.type is only a guess from the file's
        // name, and empty for an image without an extension.
        const { maxSize = "0" } = chapter.dataset;
        if (file.size > Number(maxSize)) {
            say(`The image is larger than ${Number(maxSize) >> 20} MB.`);
            return;
        }
        const body = new FormData();
        body.set("image", file);
        const label = chapter.querySelector("[data-wallpaper-upload]");
        label?.toggleAttribute("data-busy", true);
        chosen = await post(chapter.dataset.uploadUrl, body);
        label?.removeAttribute("data-busy");
    }
    chapter.addEventListener("change", async (e) => {
        if (!(e.target instanceof HTMLInputElement))
            return;
        if (e.target.type === "file") {
            const input = e.target;
            await upload(input.files);
            input.value = ""; // so that the same file can be chosen again
            return;
        }
        const form = formOf();
        // The scaling belongs to the image shown; the rest is one choice for all.
        const repeat = e.target.closest("[data-wallpaper-repeat]");
        const url = repeat?.dataset.wallpaperRepeat ?? form.action;
        const body = repeat
            ? new URLSearchParams({ repeat: e.target.value })
            : new URLSearchParams(new FormData(form));
        const choice = e.target.name === "name";
        if (await post(url, body)) {
            chosen ||= choice;
        }
        else {
            form.reset();
            preview();
        }
    });
    // An image chosen adds the brightness and the preview below, which may be out of
    // view, as this is the last chapter.
    let chosen = false;
    document.addEventListener("live:refreshed", () => {
        if (chosen)
            formOf().scrollIntoView({ block: "nearest" });
        chosen = false;
    });
    // preview shows the brightness while the slider moves, also behind the memos.
    function preview() {
        const slider = chapter.querySelector("input[type=range]");
        if (!slider)
            return;
        const level = chapter.querySelector("[data-wallpaper-brightness]");
        if (level)
            level.textContent = `${Number(slider.value) > 0 ? "+" : ""}${slider.value}%`;
        for (const el of document.querySelectorAll(".wallpaper"))
            el.style.setProperty("--wallpaper-brightness", slider.value);
    }
    chapter.addEventListener("input", (e) => {
        if (e.target instanceof HTMLInputElement && e.target.type === "range")
            preview();
    });
    // An update must not take away the slider while it is dragged.
    chapter.addEventListener("pointerdown", (e) => {
        if (!(e.target instanceof HTMLInputElement) || e.target.type !== "range")
            return;
        const release = hold();
        const stop = new AbortController();
        for (const type of ["pointerup", "pointercancel", "blur"]) {
            window.addEventListener(type, () => (stop.abort(), release?.()), { signal: stop.signal });
        }
    });
    chapter.addEventListener("click", (e) => {
        const button = e.target instanceof Element ? e.target.closest("[data-wallpaper-delete]") : null;
        if (button && confirm(`Delete the wallpaper “${button.dataset.title}”?`))
            void post(button.dataset.wallpaperDelete, "");
    });
    // Here a file is a wallpaper, so nobody else gets the event.
    for (const type of ["dragenter", "dragover", "dragleave", "drop"]) {
        chapter.addEventListener(type, (e) => {
            if (!e.dataTransfer?.types.includes("Files"))
                return;
            e.preventDefault();
            e.stopPropagation();
            const left = type === "dragleave" && !(e.relatedTarget instanceof Node && chapter.contains(e.relatedTarget));
            chapter.toggleAttribute("data-file-over", type !== "drop" && !left);
            if (type === "drop")
                void upload(e.dataTransfer.files);
        });
    }
}
