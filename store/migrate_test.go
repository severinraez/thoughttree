package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// fakeMigrations replaces the migrations for the test with n steps that
// append "up<i>" or "down<i>" to *calls. Step i takes version i to i+1.
func fakeMigrations(t *testing.T, n int, calls *[]string) []migration {
	t.Helper()
	ms := make([]migration, n)
	for i := range ms {
		ms[i] = migration{
			name: fmt.Sprintf("step %d", i),
			up: func(dir string) error {
				*calls = append(*calls, fmt.Sprintf("up%d", i))
				return nil
			},
			down: func(dir string, force bool) error {
				*calls = append(*calls, fmt.Sprintf("down%d", i))
				return nil
			},
		}
	}
	useMigrations(t, ms)
	return ms
}

// useMigrations swaps the package's migrations for ms during the test.
func useMigrations(t *testing.T, ms []migration) {
	t.Helper()
	old := migrations
	migrations = ms
	t.Cleanup(func() { migrations = old })
}

func noLog(string, ...any) {}

func writeSchemaFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "schema.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// readSchemaFile returns the raw fields of dir/schema.json.
func readSchemaFile(t *testing.T, dir string) map[string]int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]int
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("schema.json: %v: %s", err, data)
	}
	return m
}

func wantSchema(t *testing.T, dir string, want map[string]int) {
	t.Helper()
	if got := readSchemaFile(t, dir); !maps.Equal(got, want) {
		t.Errorf("schema.json = %v; want %v", got, want)
	}
}

// ideaFolder makes dir look like a folder of today's format with one idea.
func ideaFolder(t *testing.T, dir string) {
	t.Helper()
	idea := filepath.Join(dir, "0123abcd")
	if err := os.MkdirAll(filepath.Join(idea, "memos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(idea, "idea.json"), []byte(`{"id":"0123abcd","title":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// snapshot returns every file below dir with its content.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		files[strings.TrimPrefix(path, dir)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestOpenFreshFolderIsLatest(t *testing.T) {
	var calls []string
	fakeMigrations(t, 2, &calls)
	dir := filepath.Join(t.TempDir(), "ideas")
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("ran %v on a fresh folder", calls)
	}
	wantSchema(t, dir, map[string]int{"version": 2})
	if _, err := os.Stat(filepath.Join(dir, ".migrations")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("backup made for a fresh folder: %v", err)
	}
}

func TestFolderWithIdeasIsVersion0(t *testing.T) {
	var calls []string
	fakeMigrations(t, 2, &calls)
	dir := t.TempDir()
	ideaFolder(t, dir)
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if want := []string{"up0", "up1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 2})
}

func TestSchemaTooNew(t *testing.T) {
	var calls []string
	fakeMigrations(t, 2, &calls)
	dir := t.TempDir()
	ideaFolder(t, dir)
	writeSchemaFile(t, dir, `{"version": 3}`)
	before := snapshot(t, dir)

	_, err := Open(dir)
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Errorf("Open = %v; want ErrSchemaTooNew", err)
	} else if !strings.Contains(err.Error(), "-migrate-to 2") {
		t.Errorf("error %q does not say to migrate to 2", err)
	}
	if err := Migrate(dir, 0, true, noLog); !errors.Is(err, ErrSchemaTooNew) {
		t.Errorf("Migrate = %v; want ErrSchemaTooNew", err)
	}
	if len(calls) != 0 {
		t.Errorf("ran %v", calls)
	}
	if after := snapshot(t, dir); !maps.Equal(before, after) {
		t.Errorf("files changed:\nbefore %v\nafter  %v", before, after)
	}
}

func TestSchemaFileRejected(t *testing.T) {
	fakeMigrations(t, 2, new([]string))
	for _, content := range []string{
		`{"version": 1, "colour": "red"}`,
		`{"version": -1}`,
		`{}`,
		`{"version": 1, "step_to": 3}`,
		`not json`,
	} {
		dir := t.TempDir()
		writeSchemaFile(t, dir, content)
		if _, err := Open(dir); err == nil {
			t.Errorf("Open with schema.json %s succeeded", content)
		}
		if err := Migrate(dir, 1, false, noLog); err == nil {
			t.Errorf("Migrate with schema.json %s succeeded", content)
		}
	}
}

func TestMigrateTargetOutOfRange(t *testing.T) {
	fakeMigrations(t, 2, new([]string))
	dir := t.TempDir()
	for _, to := range []int{-1, 3} {
		if err := Migrate(dir, to, false, noLog); err == nil {
			t.Errorf("Migrate to %d succeeded", to)
		}
	}
}

func TestMigrateMissingFolder(t *testing.T) {
	fakeMigrations(t, 2, new([]string))
	dir := filepath.Join(t.TempDir(), "missing")
	if err := Migrate(dir, 1, false, noLog); err == nil {
		t.Error("Migrate on a missing folder succeeded")
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Migrate created the folder: %v", err)
	}
}

func TestMigrateUpAndDown(t *testing.T) {
	dir := t.TempDir()
	ideaFolder(t, dir)
	var calls []string
	ms := fakeMigrations(t, 3, &calls)
	// Each step sees schema.json name the version it starts from and the
	// one it goes to.
	for i := range ms {
		up, down := ms[i].up, ms[i].down
		ms[i].up = func(d string) error {
			wantSchema(t, dir, map[string]int{"version": i, "step_to": i + 1})
			return up(d)
		}
		ms[i].down = func(d string, force bool) error {
			wantSchema(t, dir, map[string]int{"version": i + 1, "step_to": i})
			return down(d, force)
		}
	}
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	if err := Migrate(dir, 3, false, logf); err != nil {
		t.Fatal(err)
	}
	if want := []string{"up0", "up1", "up2"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 3})
	if len(logged) == 0 || !strings.Contains(strings.Join(logged, "\n"), "step 1") {
		t.Errorf("log %q does not name the steps", logged)
	}

	calls = nil
	if err := Migrate(dir, 1, false, logf); err != nil {
		t.Fatal(err)
	}
	if want := []string{"down2", "down1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 1})

	calls = nil
	if err := Migrate(dir, 1, false, logf); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("migrating to the current version ran %v", calls)
	}
}

func TestMigrateStopsAtFailedStep(t *testing.T) {
	dir := t.TempDir()
	ideaFolder(t, dir)
	var calls []string
	ms := fakeMigrations(t, 3, &calls)
	broken := true
	up := ms[1].up
	ms[1].up = func(d string) error {
		if broken {
			calls = append(calls, "fail1")
			return errors.New("boom")
		}
		return up(d)
	}

	err := Migrate(dir, 3, false, noLog)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Migrate = %v; want the step's error", err)
	}
	if want := []string{"up0", "fail1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 1, "step_to": 2})

	broken = false
	calls = nil
	if err := Migrate(dir, 3, false, noLog); err != nil {
		t.Fatal(err)
	}
	if want := []string{"up1", "up2"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 3})
}

func TestMigrateBacksUp(t *testing.T) {
	dir := t.TempDir()
	ideaFolder(t, dir)
	os.MkdirAll(filepath.Join(dir, ".migrations", "older"), 0o755)
	os.WriteFile(filepath.Join(dir, ".migrations", "older", "x"), []byte("x"), 0o644)
	ms := fakeMigrations(t, 1, new([]string))
	// The step changes the idea; the backup keeps it as it was.
	ms[0].up = func(d string) error {
		return os.WriteFile(filepath.Join(d, "0123abcd", "idea.json"), []byte("changed"), 0o644)
	}
	var logged []string
	logf := func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) }

	if err := Migrate(dir, 1, false, logf); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, ".migrations"))
	if err != nil {
		t.Fatal(err)
	}
	var backups []string
	for _, e := range entries {
		if e.Name() != "older" {
			backups = append(backups, e.Name())
		}
	}
	if len(backups) != 1 || !regexp.MustCompile(`^backup-v0-to-v1-\d{8}T\d{6}Z$`).MatchString(backups[0]) {
		t.Fatalf("backups = %v", backups)
	}
	backup := filepath.Join(dir, ".migrations", backups[0])
	got := snapshot(t, backup)
	want := map[string]string{
		"/0123abcd/idea.json": `{"id":"0123abcd","title":"x"}`,
		"/schema.json":        "{\n  \"version\": 0\n}\n",
	}
	if !maps.Equal(got, want) {
		t.Errorf("backup = %v; want %v", got, want)
	}
	if fi, err := os.Stat(filepath.Join(backup, "0123abcd", "memos")); err != nil || !fi.IsDir() {
		t.Errorf("empty folder not backed up: %v", err)
	}
	if !strings.Contains(strings.Join(logged, "\n"), backup) {
		t.Errorf("log %q does not name the backup %s", logged, backup)
	}
}

func TestDownRefusesWithoutForce(t *testing.T) {
	dir := t.TempDir()
	ideaFolder(t, dir)
	var calls []string
	ms := fakeMigrations(t, 1, &calls)
	ms[0].down = func(d string, force bool) error {
		if !force {
			return errors.New("would lose things; -force accepts it")
		}
		calls = append(calls, "down0 forced")
		return nil
	}
	if err := Migrate(dir, 1, false, noLog); err != nil {
		t.Fatal(err)
	}

	if err := Migrate(dir, 0, false, noLog); err == nil || !strings.Contains(err.Error(), "-force") {
		t.Fatalf("Migrate down without force = %v", err)
	}
	wantSchema(t, dir, map[string]int{"version": 1, "step_to": 0})

	if err := Migrate(dir, 0, true, noLog); err != nil {
		t.Fatal(err)
	}
	if want := []string{"up0", "down0 forced"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 0})
}

func TestOpenFinishesInterruptedUp(t *testing.T) {
	var calls []string
	fakeMigrations(t, 2, &calls)
	dir := t.TempDir()
	ideaFolder(t, dir)
	writeSchemaFile(t, dir, `{"version": 1, "step_to": 2}`)
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if want := []string{"up1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 2})
}

func TestOpenRefusesInterruptedDown(t *testing.T) {
	var calls []string
	fakeMigrations(t, 2, &calls)
	dir := t.TempDir()
	ideaFolder(t, dir)
	writeSchemaFile(t, dir, `{"version": 2, "step_to": 1}`)

	_, err := Open(dir)
	if err == nil || !strings.Contains(err.Error(), "-migrate-to 1") {
		t.Fatalf("Open = %v; want a refusal that says -migrate-to 1", err)
	}
	if len(calls) != 0 {
		t.Errorf("Open ran %v", calls)
	}
	wantSchema(t, dir, map[string]int{"version": 2, "step_to": 1})

	if err := Migrate(dir, 1, false, noLog); err != nil {
		t.Fatal(err)
	}
	if want := []string{"down1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %v; want %v", calls, want)
	}
	wantSchema(t, dir, map[string]int{"version": 1})
	if _, err := Open(dir); err != nil {
		t.Errorf("Open after finishing the down step: %v", err)
	}
}

func TestIdeasIgnoresBackups(t *testing.T) {
	fakeMigrations(t, 1, new([]string))
	dir := t.TempDir()
	ideaFolder(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".migrations")); err != nil {
		t.Fatalf("no backup made: %v", err)
	}
	ideas, err := s.Ideas()
	if err != nil {
		t.Fatal(err)
	}
	if len(ideas) != 1 || ideas[0].ID != "0123abcd" {
		t.Errorf("Ideas() = %+v; want only 0123abcd", ideas)
	}
}
