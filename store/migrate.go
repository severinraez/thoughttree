package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrSchemaTooNew is returned when the ideas folder has a schema version
// newer than this build knows.
var ErrSchemaTooNew = errors.New("schema version too new")

// A migration changes the files in the ideas folder from one schema version
// to the next. See "Schema migrations" in design.md for the rules a
// migration must follow.
type migration struct {
	name string                             // short, for logs
	up   func(dir string) error             // from version i to i+1
	down func(dir string, force bool) error // from version i+1 to i
}

// migrations are the schema migrations in order: migrations[i] takes the
// ideas folder from version i to i+1. A new migration is appended; existing
// ones never change. It is a variable so that tests can swap it.
var migrations = []migration{
	linksAsRecords,       // 0 -> 1, in migrate_links.go
	archivedBy,           // 1 -> 2, in migrate_archived_by.go
	readsFromTranscripts, // 2 -> 3, in migrate_reads.go
	questionsAsList,      // 3 -> 4, in migrate_questions.go
	noStatusOptions,      // 4 -> 5, in migrate_status.go
	placeholdersAsMemos,  // 5 -> 6, in migrate_placeholders.go
}

// latest returns the latest schema version this build knows.
func latest() int { return len(migrations) }

// schema is the content of <ideas>/schema.json. StepTo is set while a step
// from Version to StepTo runs.
type schema struct {
	Version *int `json:"version"`
	StepTo  *int `json:"step_to,omitempty"`
}

const schemaName = "schema.json"

// backupDir is where Migrate keeps backups. Its name starts with a dot, so
// it is no valid ID and Ideas skips it.
const backupDir = ".migrations"

// Migrate migrates the ideas folder dir up or down to schema version to.
// First it finishes a step that was interrupted. Before running any step it
// copies the folder to <dir>/.migrations. A down step that would lose data
// refuses unless force is set. Progress is logged with logf, which may be
// nil.
func Migrate(dir string, to int, force bool, logf func(format string, args ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	version, stepTo, err := currentSchema(dir)
	if err != nil {
		return err
	}
	if err := checkKnown(dir, version, stepTo); err != nil {
		return err
	}
	if to < 0 || to > latest() {
		return fmt.Errorf("migrate %s: schema version %d is unknown; this build knows 0 to %d", dir, to, latest())
	}
	if stepTo < 0 && version == to {
		return nil
	}
	backup, err := backUp(dir, version, to)
	if err != nil {
		return err
	}
	logf("schema: backed up %s to %s", dir, backup)

	v := version
	if stepTo >= 0 {
		logf("schema: finishing the interrupted step from version %d to %d", v, stepTo)
		if err := runStep(dir, v, stepTo, force, logf); err != nil {
			return err
		}
		v = stepTo
	}
	for v != to {
		next := v + 1
		if to < v {
			next = v - 1
		}
		if err := runStep(dir, v, next, force, logf); err != nil {
			return err
		}
		v = next
	}
	return nil
}

// openSchema brings the ideas folder dir up to the latest schema version for
// Open. It refuses to finish an interrupted down step: only -migrate-to goes
// down.
func openSchema(dir string, logf func(string, ...any)) error {
	s, err := readSchema(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && *s.StepTo >= 0 && *s.StepTo < *s.Version {
		if err := checkKnown(dir, *s.Version, *s.StepTo); err != nil {
			return err
		}
		return fmt.Errorf("ideas folder %s: migrating down from schema version %d to %d did not finish; run -migrate-to %d (or lower) again",
			dir, *s.Version, *s.StepTo, *s.StepTo)
	}
	return Migrate(dir, latest(), false, logf)
}

// checkKnown returns an error wrapping ErrSchemaTooNew if version or stepTo
// is newer than this build knows.
func checkKnown(dir string, version, stepTo int) error {
	if version > latest() || stepTo > latest() {
		return fmt.Errorf("ideas folder %s is at schema version %d, but this build knows only up to %d; run the newer build with -migrate-to %d first: %w",
			dir, max(version, stepTo), latest(), latest(), ErrSchemaTooNew)
	}
	return nil
}

// runStep runs the migration from version from to version to, one apart,
// and records it in schema.json before and after.
func runStep(dir string, from, to int, force bool, logf func(string, ...any)) error {
	if err := writeSchema(dir, from, to); err != nil {
		return err
	}
	var err error
	var m migration
	if to > from {
		m = migrations[from]
		logf("schema: up from version %d to %d (%s)", from, to, m.name)
		err = m.up(dir)
	} else {
		m = migrations[to]
		logf("schema: down from version %d to %d (%s)", from, to, m.name)
		err = m.down(dir, force)
	}
	if err != nil {
		return fmt.Errorf("migrate %s from schema version %d to %d (%s): %w", dir, from, to, m.name, err)
	}
	if err := writeSchema(dir, to, -1); err != nil {
		return err
	}
	logf("schema: version %d reached", to)
	return nil
}

// currentSchema returns the folder's schema version and the version an
// unfinished step goes to, or -1 if there is none. A folder without
// schema.json is at the latest version if it holds no idea folders and at
// version 0 otherwise; currentSchema then writes schema.json.
func currentSchema(dir string) (version, stepTo int, err error) {
	s, err := readSchema(dir)
	if err == nil {
		return *s.Version, *s.StepTo, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return 0, 0, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0, fmt.Errorf("read schema version: %w", err)
	}
	version = latest()
	for _, e := range entries {
		if e.IsDir() && validID(e.Name()) {
			version = 0 // ideas from before schema versions
			break
		}
	}
	if err := writeSchema(dir, version, -1); err != nil {
		return 0, 0, err
	}
	return version, -1, nil
}

// readSchema reads and checks dir/schema.json. StepTo is -1 if the file has
// none. A missing file gives an error wrapping fs.ErrNotExist.
func readSchema(dir string) (schema, error) {
	path := filepath.Join(dir, schemaName)
	data, err := os.ReadFile(path)
	if err != nil {
		return schema{}, err
	}
	var s schema
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return schema{}, fmt.Errorf("read %s: %w (this build may be too old for it)", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return schema{}, fmt.Errorf("read %s: unexpected data after the object", path)
	}
	if s.Version == nil || *s.Version < 0 {
		return schema{}, fmt.Errorf("read %s: no valid version", path)
	}
	if s.StepTo == nil {
		none := -1
		s.StepTo = &none
	} else if d := *s.StepTo - *s.Version; d != 1 && d != -1 {
		return schema{}, fmt.Errorf("read %s: step_to %d is not next to version %d", path, *s.StepTo, *s.Version)
	}
	return s, nil
}

// writeSchema writes dir/schema.json. stepTo -1 leaves step_to out.
func writeSchema(dir string, version, stepTo int) error {
	s := schema{Version: &version}
	if stepTo >= 0 {
		s.StepTo = &stepTo
	}
	return writeJSON(filepath.Join(dir, schemaName), s)
}

// backUp copies dir, without its .migrations folder, to a new folder in
// .migrations and returns its path.
func backUp(dir string, from, to int) (string, error) {
	name := fmt.Sprintf("backup-v%d-to-v%d-%s", from, to, time.Now().UTC().Format("20060102T150405Z"))
	if err := os.MkdirAll(filepath.Join(dir, backupDir), 0o755); err != nil {
		return "", fmt.Errorf("back up %s: %w", dir, err)
	}
	dst := filepath.Join(dir, backupDir, name)
	for i := 2; ; i++ {
		err := os.Mkdir(dst, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("back up %s: %w", dir, err)
		}
		dst = filepath.Join(dir, backupDir, fmt.Sprintf("%s-%d", name, i))
	}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil || rel == "." {
			return err
		}
		if rel == backupDir {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.Mkdir(target, 0o755)
		case d.Type().IsRegular():
			return copyFile(path, target)
		default:
			return fmt.Errorf("%s is neither a file nor a folder", path)
		}
	})
	if err != nil {
		return "", fmt.Errorf("back up %s: %w", dir, err)
	}
	return dst, nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}
