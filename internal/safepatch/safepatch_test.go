package safepatch

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// This deliberately tiny test codec is not a YAML implementation and must not
// be used for real configurations.
type testCodec struct {
	invalid, unrelated, invalidStage bool
	validations                      int
}

func (c *testCodec) Validate(b []byte) error {
	c.validations++
	if c.invalid || (c.invalidStage && c.validations >= 5) {
		return errors.New("invalid")
	}
	_, err := strconv.Atoi(string(b))
	return err
}
func (c *testCodec) Patch(_ []byte, changes []Change) ([]byte, error) {
	if c.unrelated {
		return []byte("999"), nil
	}
	return []byte(strconv.FormatInt(changes[0].Value.Integer, 10)), nil
}
func (c *testCodec) Verify(_, candidate []byte, changes []Change) error {
	if string(candidate) != strconv.FormatInt(changes[0].Value.Integer, 10) {
		return errors.New("unexpected change")
	}
	return nil
}
func (c *testCodec) Describe(_, _ []byte, _ []Change) (Description, error) {
	return Description{Routes: []string{"model"}, Warnings: []string{"restart may be required"}}, nil
}

type testGuard struct {
	mu    sync.Mutex
	deny  bool
	calls int
}

func (g *testGuard) Acquire(_, _ string) (func(), error) {
	if g.deny {
		return nil, errors.New("denied")
	}
	g.mu.Lock()
	g.calls++
	return g.mu.Unlock, nil
}
func setup(t *testing.T) (*Engine, *testCodec, *testGuard, string, string) {
	t.Helper()
	dir := t.TempDir()
	config := filepath.Join(dir, "config.yml")
	backups := filepath.Join(dir, "backups")
	if err := os.Mkdir(backups, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("10"), 0600); err != nil {
		t.Fatal(err)
	}
	c := &testCodec{}
	g := &testGuard{}
	e, err := New(config, backups, c, g, []Rule{{Target: "model", Field: "max-context-length", Kind: "int", Min: 1, Max: 100}})
	if err != nil {
		t.Fatal(err)
	}
	return e, c, g, config, backups
}
func change(n int64) Change {
	return Change{Target: "model", Field: "max-context-length", Value: Value{Kind: "int", Integer: n}}
}
func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestPreviewReadOnlyAndDefensiveCopies(t *testing.T) {
	e, _, g, config, backups := setup(t)
	before, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}
	changes := []Change{change(20)}
	p, err := e.Preview(changes)
	if err != nil {
		t.Fatal(err)
	}
	changes[0].Value.Integer = 30
	got := p.Changes()
	got[0].Value.Integer = 40
	d := p.Description()
	d.Routes[0] = "changed"
	if p.Changes()[0].Value.Integer != 20 || p.Description().Routes[0] != "model" || len(p.Revision()) != 64 {
		t.Fatal("preview not isolated")
	}
	after, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(backups)
	if err != nil {
		t.Fatal(err)
	}
	if string(read(t, config)) != "10" || !before.ModTime().Equal(after.ModTime()) || len(entries) != 0 || g.calls != 0 {
		t.Fatal("preview wrote or acquired guard")
	}
	r, err := e.Apply(p, true)
	if err != nil || r == nil || string(read(t, config)) != "20" {
		t.Fatalf("apply: %v", err)
	}
}
func TestApplyBackupAndRollback(t *testing.T) {
	e, _, _, config, backups := setup(t)
	p, err := e.Preview([]Change{change(20)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Apply(p, false); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("confirmation: %v", err)
	}
	r, err := e.Apply(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if string(read(t, config)) != "20" {
		t.Fatal("not committed")
	}
	entries, err := os.ReadDir(backups)
	if err != nil || len(entries) != 1 {
		t.Fatalf("backups: %v %v", entries, err)
	}
	if !strings.HasPrefix(entries[0].Name(), "safepatch-") || string(read(t, filepath.Join(backups, entries[0].Name()))) != "10" {
		t.Fatal("bad backup")
	}
	if runtime.GOOS != "windows" {
		info, err := entries[0].Info()
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("backup mode: %v %v", info, err)
		}
	}
	if err = e.Rollback(r, false); !errors.Is(err, ErrConfirmation) {
		t.Fatal(err)
	}
	if err = e.Rollback(r, true); err != nil {
		t.Fatal(err)
	}
	if string(read(t, config)) != "10" {
		t.Fatal("not restored")
	}
	if err = e.Rollback(r, true); !errors.Is(err, ErrConflict) {
		t.Fatalf("replay: %v", err)
	}
}
func TestConflictsAndTamperedBackup(t *testing.T) {
	t.Run("apply", func(t *testing.T) {
		e, _, _, p, b := setup(t)
		preview, err := e.Preview([]Change{change(20)})
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, []byte("30"), 0600)
		if _, err = e.Apply(preview, true); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
		if string(read(t, p)) != "30" {
			t.Fatal("overwrote foreign change")
		}
		entries, _ := os.ReadDir(b)
		if len(entries) != 0 {
			t.Fatal("backup before conflict")
		}
	})
	t.Run("rollback", func(t *testing.T) {
		e, _, _, p, _ := setup(t)
		preview, _ := e.Preview([]Change{change(20)})
		r, err := e.Apply(preview, true)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(p, []byte("30"), 0600)
		if err = e.Rollback(r, true); !errors.Is(err, ErrConflict) || string(read(t, p)) != "30" {
			t.Fatalf("rollback: %v", err)
		}
	})
	t.Run("backup", func(t *testing.T) {
		e, _, _, p, _ := setup(t)
		preview, _ := e.Preview([]Change{change(20)})
		r, err := e.Apply(preview, true)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(r.backup, []byte("11"), 0600)
		if err = e.Rollback(r, true); !errors.Is(err, ErrConflict) || string(read(t, p)) != "20" {
			t.Fatalf("rollback: %v", err)
		}
	})
}
func TestRejectInvalidRequestsAndUnverifiedContent(t *testing.T) {
	e, c, g, config, _ := setup(t)
	tests := [][]Change{nil, {change(0)}, {change(101)}, {change(20), change(30)}, {{Target: "other", Field: "max-context-length", Value: Value{Kind: "int", Integer: 20}}}, {{Target: "model", Field: "secret", Value: Value{Kind: "int", Integer: 20}}}, {{Target: "model", Field: "max-context-length", Value: Value{Kind: "int", Integer: 20, Enum: "secret"}}}}
	for _, v := range tests {
		if _, err := e.Preview(v); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%v: %v", v, err)
		}
	}
	c.invalid = true
	if _, err := e.Preview([]Change{change(20)}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	c.invalid = false
	c.unrelated = true
	if _, err := e.Preview([]Change{change(20)}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	c.unrelated = false
	p, err := e.Preview([]Change{change(20)})
	if err != nil {
		t.Fatal(err)
	}
	g.deny = true
	if _, err = e.Apply(p, true); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if string(read(t, config)) != "10" {
		t.Fatal("modified")
	}
	if _, err = New(config, filepath.Dir(config), nil, g, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
func TestStageValidationFailsClosed(t *testing.T) {
	e, c, _, config, backups := setup(t)
	p, err := e.Preview([]Change{change(20)})
	if err != nil {
		t.Fatal(err)
	}
	c.invalidStage = true
	if _, err = e.Apply(p, true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("validation: %v, calls %d", err, c.validations)
	}
	if string(read(t, config)) != "10" {
		t.Fatal("modified")
	}
	entries, _ := os.ReadDir(filepath.Dir(config))
	for _, v := range entries {
		if strings.HasPrefix(v.Name(), ".safepatch-stage-") {
			t.Fatal("stage not removed")
		}
	}
	b, _ := os.ReadDir(backups)
	if len(b) != 1 || !bytes.Equal(read(t, filepath.Join(backups, b[0].Name())), []byte("10")) {
		t.Fatal("backup missing")
	}
}
func TestSymlinkTargetRejected(t *testing.T) {
	e, _, _, config, _ := setup(t)
	other := config + ".other"
	if err := os.Rename(config, other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, config); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := e.Preview([]Change{change(20)}); !errors.Is(err, ErrIO) {
		t.Fatal(err)
	}
}
func TestConcurrentApplyUnderGuard(t *testing.T) {
	e, _, _, config, backups := setup(t)
	p1, err := e.Preview([]Change{change(20)})
	if err != nil {
		t.Fatal(err)
	}
	p2, err := e.Preview([]Change{change(30)})
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, p := range []*Preview{p1, p2} {
		go func(p *Preview) { _, err := e.Apply(p, true); results <- err }(p)
	}
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, ErrConflict)) || (b == nil && errors.Is(a, ErrConflict))) {
		t.Fatalf("results: %v, %v", a, b)
	}
	value := string(read(t, config))
	if value != "20" && value != "30" {
		t.Fatalf("unexpected value: %s", value)
	}
	entries, err := os.ReadDir(backups)
	if err != nil || len(entries) != 1 {
		t.Fatalf("backups: %v, %v", entries, err)
	}
}

func TestRulesAndReceiptBoundToEngine(t *testing.T) {
	e, _, _, config, backup := setup(t)
	e2, _, _, _, _ := setup(t)
	p, _ := e.Preview([]Change{change(20)})
	if _, err := e2.Apply(p, true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	r, err := e.Apply(p, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = e2.Rollback(r, true); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	for _, rules := range [][]Rule{{{Target: "x", Field: "x", Kind: "int", Min: 10, Max: 1}}, {{Target: "x", Field: "x", Kind: "enum"}}, {{Target: "x", Field: "x", Kind: "bool"}, {Target: "x", Field: "x", Kind: "bool"}}} {
		if _, err := New(config, backup, &testCodec{}, &testGuard{}, rules); !errors.Is(err, ErrInvalid) {
			t.Fatal(fmt.Sprint(rules), err)
		}
	}
}
