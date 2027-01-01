package web

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/severinraez/thoughttree/runners"
	"github.com/severinraez/thoughttree/store"
)

// settingsFake is the part of fakeBackend for runners and instructions. Its
// methods are called with fakeBackend.mu held or take it themselves.
type settingsFake struct {
	runnerStatus map[string]runners.Status // by runner
	startRunners []store.IdeaRunners       // what each StartIdeaWithRunners got
	quickReplies []string
	wallpapers   store.Wallpapers
	wallpaper    []byte // the image added last
}

func (f *fakeBackend) Wallpapers() (store.Wallpapers, error) { return f.wallpapers, nil }

func (f *fakeBackend) AddWallpaper(title string, data []byte) error {
	if len(data) > store.MaxWallpaperSize {
		return store.ErrWallpaperSize
	}
	if string(data) == "bad" {
		return store.ErrWallpaperType
	}
	f.wallpaper = data
	f.wallpapers.Images = append(f.wallpapers.Images, store.Wallpaper{Name: "0000000a.png", Title: title})
	f.wallpapers.Current = "0000000a.png"
	return nil
}

func (f *fakeBackend) SetWallpaper(name string, brightness int) error {
	f.wallpapers.Current, f.wallpapers.Brightness = name, brightness
	return nil
}

func (f *fakeBackend) RepeatWallpaper(name string, on bool) error {
	for i := range f.wallpapers.Images {
		if f.wallpapers.Images[i].Name == name {
			f.wallpapers.Images[i].Repeat = on
			return nil
		}
	}
	return store.ErrNotFound
}

func (f *fakeBackend) DeleteWallpaper(name string) error {
	if _, ok := f.wallpapers.Get(name); !ok {
		return store.ErrNotFound
	}
	f.wallpapers = store.Wallpapers{}
	return nil
}

func (f *fakeBackend) WallpaperImage(name string) (store.Image, error) {
	if name != "0000000a.png" {
		return store.Image{}, store.ErrNotFound
	}
	return store.Image{Type: "image/png", Data: f.wallpaper}, nil
}

func (f *fakeBackend) QuickReplies() ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quickReplies, nil
}

func (f *fakeBackend) SetQuickReplies(replies []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quickReplies = replies
	return nil
}

func (f *fakeBackend) RunnerStatus(name string) runners.Status { return f.runnerStatus[name] }

// checkRunners applies the app's rules for runner settings (see
// app.SetIdeaRunners), so that the handlers' answers can be tested.
func (f *fakeBackend) checkRunners(before, allowed []string, def string) error {
	if len(allowed) == 0 {
		return fmt.Errorf("%w: allow at least one runner", store.ErrRunnerNotAllowed)
	}
	for _, n := range allowed {
		if _, ok := f.RunnerConfig().Get(n); !ok && !slices.Contains(before, n) {
			return fmt.Errorf("%w: runner %q is not configured", store.ErrRunnerNotAllowed, n)
		}
	}
	if _, ok := f.RunnerConfig().Get(def); !ok || !slices.Contains(allowed, def) {
		return fmt.Errorf("%w: the default runner %q must be allowed and configured", store.ErrRunnerNotAllowed, def)
	}
	return nil
}

func (f *fakeBackend) SetIdeaRunners(ideaID string, allowed []string, def string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.ideas {
		if f.ideas[i].ID != ideaID {
			continue
		}
		if err := f.checkRunners(f.ideas[i].Runners.AllowedOrHost(), allowed, def); err != nil {
			return err
		}
		f.ideas[i].Runners = store.IdeaRunners{Allowed: allowed, Default: def}
		return nil
	}
	return fmt.Errorf("idea %s: %w", ideaID, store.ErrNotFound)
}

func (f *fakeBackend) SetIdeaInstructions(ideaID, md string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.ideas {
		if f.ideas[i].ID == ideaID {
			f.ideas[i].Instructions = md
			return nil
		}
	}
	return fmt.Errorf("idea %s: %w", ideaID, store.ErrNotFound)
}

func (f *fakeBackend) SetSubagentInstructions(ideaID string, in store.SubagentInstructions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(in.Text) == "" {
		return store.ErrNoInstructions
	}
	if !in.All && len(in.Runners) == 0 {
		return fmt.Errorf("%w: choose at least one runner", store.ErrRunnerNotAllowed)
	}
	ins := &f.ideas[0].SubagentInstructions
	if in.ID == "" {
		in.ID = "new"
		*ins = append(*ins, in)
		return nil
	}
	i := slices.IndexFunc(*ins, func(o store.SubagentInstructions) bool { return o.ID == in.ID })
	if i < 0 {
		return store.ErrNotFound
	}
	(*ins)[i] = in
	return nil
}

func (f *fakeBackend) DeleteSubagentInstructions(ideaID, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ideas[0].SubagentInstructions = slices.DeleteFunc(f.ideas[0].SubagentInstructions, func(in store.SubagentInstructions) bool { return in.ID == id })
	return nil
}

func (f *fakeBackend) RenameIdea(ideaID, title string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.TrimSpace(title) == "" {
		return store.ErrIdeaTitle
	}
	for i := range f.ideas {
		if f.ideas[i].ID == ideaID {
			f.ideas[i].Title = title
			return nil
		}
	}
	return fmt.Errorf("idea %s: %w", ideaID, store.ErrNotFound)
}

const testRunners = `{
  "runners": {
    "devvm": {"type": "ssh", "description": "Ubuntu VM", "use_for": "code", "start": ["s"], "connect": ["c"]},
    "lab": {"type": "ssh", "color": "lime", "start": ["s"], "connect": ["c"]}
  },
  "new_idea": {"allowed": ["host", "devvm"], "default": "devvm"}
}`

// runnersBackend returns houseBackend with three runners configured; idea i1
// allows host and devvm (default devvm), and "gone", which is no longer
// configured.
func runnersBackend(t *testing.T) *fakeBackend {
	t.Helper()
	cfg, err := runners.Parse([]byte(testRunners), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	b := houseBackend()
	b.runners = cfg
	b.runnerStatus = map[string]runners.Status{
		"devvm": {State: runners.StateConnected, Version: "v1", ClaudeVersion: "2.1.353"},
		"lab":   {State: runners.StateError, Err: "runner lab: start: exit status 1"},
	}
	b.ideas[0].Runners = store.IdeaRunners{Allowed: []string{"host", "devvm", "gone"}, Default: "devvm"}
	b.ideas[0].Instructions = "Put **code** on devvm."
	return b
}

// row returns the settings row of a runner in a page.
func row(t *testing.T, page, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<tr data-runner="` + name + `".*?</tr>`).FindString(page)
	if m == "" {
		t.Fatalf("no settings row for %s", name)
	}
	return m
}

func TestSettings(t *testing.T) {
	h := Handler(runnersBackend(t))
	page := get(t, h, "/ideas/i1").Body.String()

	for _, want := range []string{
		`data-settings-toggle`,
		`<div id="settings"`,
		`action="/ideas/i1/settings/runners"`,
		`action="/ideas/i1/settings/instructions"`,
		`data-composer="instructions"`,
		"<template data-initial><p>Put <strong>code</strong> on devvm.</p>",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}

	host := row(t, page, "host")
	for _, want := range []string{`name="allowed" value="host" aria-label="Allow host" checked`, "built in", "bg-sky-500"} {
		if !strings.Contains(host, want) {
			t.Errorf("host row lacks %q:\n%s", want, host)
		}
	}
	if strings.Contains(host, `value="host" aria-label="Make host the default" checked`) {
		t.Errorf("host is shown as the default:\n%s", host)
	}

	devvm := row(t, page, "devvm")
	for _, want := range []string{
		`value="devvm" aria-label="Allow devvm" checked`,
		`value="devvm" aria-label="Make devvm the default" checked`,
		"Ubuntu VM", "For: code", `title="runner v1, claude 2.1.353">connected`,
		"bg-pink-500", "bg-pink-200", // the second hue (81ed729a) once W8 has fixed the order
	} {
		if want == "bg-pink-500" || want == "bg-pink-200" {
			want = strings.Replace(want, "pink", devvmHue(t), 1)
		}
		if !strings.Contains(devvm, want) {
			t.Errorf("devvm row lacks %q:\n%s", want, devvm)
		}
	}

	lab := row(t, page, "lab")
	for _, want := range []string{"bg-lime-600", ">error<", "runner lab: start: exit status 1"} {
		if !strings.Contains(lab, want) {
			t.Errorf("lab row lacks %q:\n%s", want, lab)
		}
	}
	if regexp.MustCompile(`value="lab" aria-label="Allow lab" checked`).MatchString(lab) {
		t.Errorf("lab is shown as allowed:\n%s", lab)
	}
	if !regexp.MustCompile(`value="lab" aria-label="Make lab the default"\s+disabled`).MatchString(lab) {
		t.Errorf("lab, not allowed, can be made the default:\n%s", lab)
	}

	gone := row(t, page, "gone")
	for _, want := range []string{"not configured", `value="gone" aria-label="Allow gone" checked`} {
		if !strings.Contains(gone, want) {
			t.Errorf("gone row lacks %q:\n%s", want, gone)
		}
	}
	if !regexp.MustCompile(`value="gone" aria-label="Make gone the default"\s+disabled`).MatchString(gone) {
		t.Errorf("gone, not configured, can be made the default:\n%s", gone)
	}
	if strings.Contains(gone, "Its colour") {
		t.Errorf("gone, not configured, has a colour:\n%s", gone)
	}
}

// devvmHue is the hue the second runner gets from the palette, so that this
// test holds before and after the hue order changes (81ed729a question 1).
func devvmHue(t *testing.T) string {
	cfg, err := runners.Parse([]byte(testRunners), "/home/u")
	if err != nil {
		t.Fatal(err)
	}
	r, _ := cfg.Get("devvm")
	return r.Color.Hue
}

func TestSettingsWithoutRunners(t *testing.T) {
	h := Handler(houseBackend())
	page := get(t, h, "/ideas/i1").Body.String()
	if !strings.Contains(page, `<div id="settings"`) || !strings.Contains(page, `data-composer="instructions"`) {
		t.Fatal("the settings with the instructions is missing without runners.json")
	}
	if strings.Contains(page, "data-settings-runners") {
		t.Error("the runners form is shown with only host configured")
	}
	if !strings.Contains(page, "runners.json") {
		t.Error("the settings do not say where runners are defined")
	}
	if !strings.Contains(page, "<template data-initial></template>") {
		t.Error("the instructions editor starts with text, but there are none")
	}
}

// The list of the settings has an entry for each chapter, in their order.
func TestSettingsChapters(t *testing.T) {
	page := get(t, Handler(runnersBackend(t)), "/ideas/i1").Body.String()
	names := func(attr string) (ns []string) {
		for _, m := range regexp.MustCompile(attr+`="([^"]+)"`).FindAllStringSubmatch(page, -1) {
			ns = append(ns, m[1])
		}
		return ns
	}
	jumps, chapters := names("data-settings-jump"), names("data-settings-chapter")
	if len(chapters) != 9 || !slices.Equal(jumps, chapters) {
		t.Errorf("the list has %q, the page %q", jumps, chapters)
	}
}

func TestSetRunners(t *testing.T) {
	b := runnersBackend(t)
	h := Handler(b)
	w := post(t, h, "/ideas/i1/settings/runners", url.Values{"runners": {"1"}, "allowed": {"host", "lab"}, "default": {"lab"}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	got := b.ideas[0].Runners
	if !slices.Equal(got.Allowed, []string{"host", "lab"}) || got.Default != "lab" {
		t.Errorf("stored %+v", got)
	}
	// Unticking a runner that is no longer configured is fine; it then
	// cannot come back.
	if w := post(t, h, "/ideas/i1/settings/runners", url.Values{"allowed": {"host"}, "default": {"host"}}); w.Code != http.StatusNoContent {
		t.Errorf("host only: status %d: %s", w.Code, w.Body)
	}
}

func TestSetRunnersRules(t *testing.T) {
	for _, tc := range []struct {
		name    string
		allowed []string
		def     string
		want    string
	}{
		{"none allowed", nil, "host", "Allow at least one runner."},
		{"default not allowed", []string{"host"}, "devvm", `The default runner "devvm" must be allowed and configured.`},
		{"no default", []string{"host"}, "", `The default runner "" must be allowed and configured.`},
		{"default not configured", []string{"host", "gone"}, "gone", `The default runner "gone" must be allowed and configured.`},
		{"unknown runner", []string{"host", "nope"}, "host", `Runner "nope" is not configured.`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := runnersBackend(t)
			before := b.ideas[0].Runners
			w := post(t, Handler(b), "/ideas/i1/settings/runners", url.Values{"runners": {"1"}, "allowed": tc.allowed, "default": {tc.def}})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400: %s", w.Code, w.Body)
			}
			if got := strings.TrimSpace(w.Body.String()); got != tc.want {
				t.Errorf("message %q, want %q", got, tc.want)
			}
			if !slices.Equal(b.ideas[0].Runners.Allowed, before.Allowed) || b.ideas[0].Runners.Default != before.Default {
				t.Errorf("stored %+v despite the error", b.ideas[0].Runners)
			}
		})
	}
}

func TestSetRunnersUnknownIdea(t *testing.T) {
	w := post(t, Handler(runnersBackend(t)), "/ideas/nope/settings/runners", url.Values{"allowed": {"host"}, "default": {"host"}})
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d, want 404", w.Code)
	}
}

func TestSetInstructions(t *testing.T) {
	b := runnersBackend(t)
	h := Handler(b)
	w := post(t, h, "/ideas/i1/settings/instructions", url.Values{"text": {"Research on **host**.\r\nCode on devvm."}})
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if got := b.ideas[0].Instructions; got != "Research on **host**.\nCode on devvm." {
		t.Errorf("stored %q", got)
	}
	if w := post(t, h, "/ideas/i1/settings/instructions", url.Values{"text": {""}}); w.Code != http.StatusNoContent || b.ideas[0].Instructions != "" {
		t.Errorf("clearing: status %d, stored %q", w.Code, b.ideas[0].Instructions)
	}
}

func TestRenameIdea(t *testing.T) {
	b := houseBackend()
	h := Handler(b)
	if w := post(t, h, "/ideas/i1/settings/title", url.Values{"title": {`My "house"`}}); w.Code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	page := get(t, h, "/ideas/i1").Body.String()
	for _, want := range []string{
		`<title>My &#34;house&#34;</title>`,
		`name="title" value="My &#34;house&#34;"`,
		`>My &#34;house&#34;</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if w := post(t, h, "/ideas/i1/settings/title", url.Values{"title": {" "}}); w.Code != http.StatusBadRequest || strings.TrimSpace(w.Body.String()) != "The idea needs a name." {
		t.Errorf("empty: status %d: %s", w.Code, w.Body)
	}
	if w := post(t, h, "/ideas/nope/settings/title", url.Values{"title": {"x"}}); w.Code != http.StatusNotFound {
		t.Errorf("unknown idea: status %d, want 404", w.Code)
	}
}

func TestNewIdeaRunners(t *testing.T) {
	b := runnersBackend(t)
	h := Handler(b)
	page := get(t, h, "/ideas/new").Body.String()
	for _, want := range []string{
		`name="runners" value="1"`,
		`name="allowed" value="host" checked`,
		`name="allowed" value="devvm" checked`,
		`<option value="devvm" selected>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("new-idea page lacks %q", want)
		}
	}
	if strings.Contains(page, `name="allowed" value="lab" checked`) {
		t.Error("lab is ticked, but new_idea does not allow it")
	}

	start := func(form url.Values) (int, string) {
		w := postMultipart(t, h, "/ideas", form)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if code, body := start(url.Values{"text": {"x"}, "runners": {"1"}, "allowed": {"host", "lab"}, "default": {"lab"}}); code != http.StatusSeeOther {
		t.Fatalf("status %d: %s", code, body)
	}
	if got := b.startRunners[0]; !slices.Equal(got.Allowed, []string{"host", "lab"}) || got.Default != "lab" {
		t.Errorf("started with %+v", got)
	}
	if code, body := start(url.Values{"text": {"x"}, "runners": {"1"}, "default": {"host"}}); code != http.StatusBadRequest || body != "Allow at least one runner." {
		t.Errorf("none allowed: status %d: %s", code, body)
	}
	// Without the row (only host configured), runners.json decides.
	if code, body := start(url.Values{"text": {"x"}}); code != http.StatusSeeOther {
		t.Fatalf("without the row: status %d: %s", code, body)
	}
	if got := b.startRunners[len(b.startRunners)-1]; got.Allowed != nil || got.Default != "" {
		t.Errorf("without the row, started with %+v", got)
	}
}

func TestNewIdeaWithoutRunners(t *testing.T) {
	page := get(t, Handler(houseBackend()), "/ideas/new").Body.String()
	if strings.Contains(page, `name="runners"`) {
		t.Error("the runner row is shown with only host configured")
	}
}

// postMultipart posts form as multipart/form-data, as composer.ts does.
func postMultipart(t *testing.T, h http.Handler, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, vs := range form {
		for _, v := range vs {
			if err := mw.WriteField(k, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
