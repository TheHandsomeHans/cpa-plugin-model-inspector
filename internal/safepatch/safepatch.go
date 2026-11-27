// Package safepatch implements an opt-in, narrowly scoped configuration patch flow.
//
// This package does not implement YAML. A trusted, version-specific Codec must
// reject malformed, unsupported or ambiguous documents (including anchors and
// multiple documents unless it can prove their safe handling), validate the
// schema, and prove that only the selected fields changed. No codec is supplied
// by default. Codec implementations are part of the security boundary.
//
// Guard is also part of that boundary: the standard library cannot provide an
// atomic compare-and-swap against arbitrary external file writers. All writers,
// including the core and administrators, must participate in the same lock, or
// writes must be otherwise excluded for the entire guarded operation. The guard
// must also ensure trusted directories, no path substitution or hard links,
// private backups (including Windows ACLs), and atomic replacement on the actual
// filesystem. An uncooperative writer invalidates these guarantees. Preview does
// not acquire the guard, create files, or change any filesystem metadata.
package safepatch

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrUnavailable  = errors.New("safepatch: trusted codec and guard are required")
	ErrInvalid      = errors.New("safepatch: invalid request or unsupported document")
	ErrConflict     = errors.New("safepatch: revision conflict")
	ErrConfirmation = errors.New("safepatch: explicit confirmation required")
	ErrIO           = errors.New("safepatch: filesystem operation failed")
)

// Value is deliberately limited to an integer, boolean, or preapproved enum.
// Free-form strings, configuration text and secrets are not accepted.
type Value struct {
	Kind    string
	Integer int64
	Boolean bool
	Enum    string
}
type Change struct {
	Target, Field string
	Value         Value
}

// Rule is configured by trusted application code, never by a request. A target
// identifies an existing model; the codec must reject additions and removals.
type Rule struct {
	Target, Field, Kind string
	Min, Max            int64
	Enums               []string
}

// Description is trusted, public metadata only. It must not contain secrets,
// URLs, headers, raw configuration, or sensitive field values.
type Description struct{ Routes, Warnings []string }

// Codec is a trusted implementation for one verified core schema/version. Patch
// and Verify must validate both documents; Verify must prove the entire semantic
// diff is exactly changes, with no unrelated changes or model additions/deletions.
// Describe must enumerate all affected routes and warnings without secrets.
// Implementations must preserve comments and unknown fields where possible.
type Codec interface {
	Patch(original []byte, changes []Change) ([]byte, error)
	Verify(original, candidate []byte, changes []Change) error
	Validate(document []byte) error
	Describe(original, candidate []byte, changes []Change) (Description, error)
}

// Guard acquires an exclusive cross-process, cross-writer lease. It must fail if
// the guarantees described in the package comment cannot be established. It
// must cover both paths until release, and release must not panic. In particular,
// on Windows file modes alone do not establish private backup ACLs.
type Guard interface {
	Acquire(configPath, backupDir string) (release func(), err error)
}

type Engine struct {
	config, backup string
	codec          Codec
	guard          Guard
	rules          map[string]Rule
}
type Preview struct {
	owner               *Engine
	original, candidate []byte
	changes             []Change
	base, result        [32]byte
	description         Description
}
type Receipt struct {
	owner         *Engine
	backup        string
	before, after [32]byte
}

// New accepts paths from trusted host configuration, not from an API request.
// No filesystem access or writes are performed. The backup directory must already
// exist and must not be served publicly. No built-in codec or guard is provided.
func New(configPath, backupDir string, codec Codec, guard Guard, rules []Rule) (*Engine, error) {
	if codec == nil || guard == nil {
		return nil, ErrUnavailable
	}
	if !filepath.IsAbs(configPath) || !filepath.IsAbs(backupDir) {
		return nil, ErrInvalid
	}
	configPath, backupDir = filepath.Clean(configPath), filepath.Clean(backupDir)
	if configPath == backupDir {
		return nil, ErrInvalid
	}
	e := &Engine{config: configPath, backup: backupDir, codec: codec, guard: guard, rules: make(map[string]Rule)}
	for _, r := range rules {
		if r.Target == "" || r.Field == "" || (r.Kind != "int" && r.Kind != "bool" && r.Kind != "enum") || (r.Kind == "int" && r.Min > r.Max) || (r.Kind == "enum" && len(r.Enums) == 0) {
			return nil, ErrInvalid
		}
		k := key(r.Target, r.Field)
		if _, ok := e.rules[k]; ok {
			return nil, ErrInvalid
		}
		r.Enums = append([]string(nil), r.Enums...)
		e.rules[k] = r
	}
	return e, nil
}
func key(a, b string) string           { return fmt.Sprintf("%d:%s%s", len(a), a, b) }
func cloneChanges(c []Change) []Change { return append([]Change(nil), c...) }
func cloneBytes(b []byte) []byte       { return append([]byte(nil), b...) }
func (e *Engine) check(c []Change) error {
	if len(c) == 0 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, x := range c {
		k := key(x.Target, x.Field)
		r, ok := e.rules[k]
		if !ok || seen[k] || x.Value.Kind != r.Kind {
			return ErrInvalid
		}
		seen[k] = true
		switch r.Kind {
		case "int":
			if x.Value.Integer < r.Min || x.Value.Integer > r.Max || x.Value.Boolean || x.Value.Enum != "" {
				return ErrInvalid
			}
		case "bool":
			if x.Value.Integer != 0 || x.Value.Enum != "" {
				return ErrInvalid
			}
		case "enum":
			if x.Value.Integer != 0 || x.Value.Boolean {
				return ErrInvalid
			}
			found := false
			for _, v := range r.Enums {
				if x.Value.Enum == v {
					found = true
					break
				}
			}
			if !found {
				return ErrInvalid
			}
		}
	}
	return nil
}
func readRegular(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, ErrIO
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, ErrIO
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, nil, ErrIO
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, nil, ErrIO
	}
	return b, opened, nil
}

// Preview reads the configured file only and never writes, even on failure.
func (e *Engine) Preview(changes []Change) (*Preview, error) {
	if err := e.check(changes); err != nil {
		return nil, err
	}
	changes = cloneChanges(changes)
	original, _, err := readRegular(e.config)
	if err != nil {
		return nil, err
	}
	if e.codec.Validate(cloneBytes(original)) != nil {
		return nil, ErrInvalid
	}
	candidate, err := e.codec.Patch(cloneBytes(original), cloneChanges(changes))
	if err != nil {
		return nil, ErrInvalid
	}
	candidate = cloneBytes(candidate)
	if bytes.Equal(original, candidate) || e.codec.Validate(cloneBytes(candidate)) != nil || e.codec.Verify(cloneBytes(original), cloneBytes(candidate), cloneChanges(changes)) != nil {
		return nil, ErrInvalid
	}
	d, err := e.codec.Describe(cloneBytes(original), cloneBytes(candidate), cloneChanges(changes))
	if err != nil {
		return nil, ErrInvalid
	}
	d.Routes = append([]string(nil), d.Routes...)
	d.Warnings = append([]string(nil), d.Warnings...)
	return &Preview{owner: e, original: original, candidate: candidate, changes: changes, base: sha256.Sum256(original), result: sha256.Sum256(candidate), description: d}, nil
}

// Revision returns the original SHA-256 token. Changes contains only the selected,
// allowlisted public values; Description must be safe to display by codec contract.
func (p *Preview) Revision() string  { return hex.EncodeToString(p.base[:]) }
func (p *Preview) Changes() []Change { return cloneChanges(p.changes) }
func (p *Preview) Description() Description {
	return Description{Routes: append([]string(nil), p.description.Routes...), Warnings: append([]string(nil), p.description.Warnings...)}
}

func (e *Engine) acquire() (func(), error) {
	release, err := e.guard.Acquire(e.config, e.backup)
	if err != nil || release == nil {
		return nil, ErrUnavailable
	}
	return release, nil
}
func writeFile(f *os.File, data []byte) error {
	if _, err := f.Write(data); err != nil {
		return ErrIO
	}
	if err := f.Sync(); err != nil {
		return ErrIO
	}
	if err := f.Close(); err != nil {
		return ErrIO
	}
	return nil
}
func (e *Engine) backupFile(data []byte) (string, error) {
	var n [16]byte
	if _, err := rand.Read(n[:]); err != nil {
		return "", ErrIO
	}
	path := filepath.Join(e.backup, "safepatch-"+time.Now().UTC().Format("20060102T150405.000000000Z")+"-"+hex.EncodeToString(n[:])+".bak")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", ErrIO
	}
	if err = writeFile(f, data); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	stored, _, err := readRegular(path)
	if err != nil || !bytes.Equal(stored, data) {
		os.Remove(path)
		return "", ErrIO
	}
	return path, nil
}

// stageAndReplace writes and verifies the staged bytes before the atomic rename.
// The guard must ensure the rename has atomic replacement semantics and that the
// target permissions/ACL remain appropriate after replacement.
func (e *Engine) stageAndReplace(data []byte, mode os.FileMode, validate func([]byte) error, expected [32]byte) error {
	f, err := os.CreateTemp(filepath.Dir(e.config), ".safepatch-stage-*")
	if err != nil {
		return ErrIO
	}
	name := f.Name()
	defer os.Remove(name)
	if err = writeFile(f, data); err != nil {
		f.Close()
		return err
	}
	staged, _, err := readRegular(name)
	if err != nil || !bytes.Equal(staged, data) || validate(staged) != nil {
		return ErrInvalid
	}
	if err = os.Chmod(name, mode.Perm()); err != nil {
		return ErrIO
	}
	current, _, err := readRegular(e.config)
	if err != nil {
		return err
	}
	if sha256.Sum256(current) != expected {
		return ErrConflict
	}
	if err = os.Rename(name, e.config); err != nil {
		return ErrIO
	}
	return nil
}

// Apply commits exactly one preview after explicit confirmation. On success the
// receipt can be used for a conflict-checked rollback. The caller must arrange
// reload/restart and verify effective values and health; no reload is assumed.
func (e *Engine) Apply(p *Preview, confirmed bool) (*Receipt, error) {
	if !confirmed {
		return nil, ErrConfirmation
	}
	if p == nil || p.owner != e {
		return nil, ErrInvalid
	}
	release, err := e.acquire()
	if err != nil {
		return nil, err
	}
	defer release()
	current, info, err := readRegular(e.config)
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(current) != p.base {
		return nil, ErrConflict
	}
	if e.check(p.changes) != nil || e.codec.Validate(cloneBytes(current)) != nil || e.codec.Validate(cloneBytes(p.candidate)) != nil || e.codec.Verify(cloneBytes(current), cloneBytes(p.candidate), cloneChanges(p.changes)) != nil {
		return nil, ErrInvalid
	}
	backup, err := e.backupFile(current)
	if err != nil {
		return nil, err
	}
	err = e.stageAndReplace(p.candidate, info.Mode(), func(staged []byte) error {
		if e.codec.Validate(cloneBytes(staged)) != nil {
			return ErrInvalid
		}
		return e.codec.Verify(cloneBytes(current), cloneBytes(staged), cloneChanges(p.changes))
	}, p.base)
	if err != nil {
		return nil, err
	}
	return &Receipt{owner: e, backup: backup, before: p.base, after: p.result}, nil
}

// Rollback restores the exact backed-up bytes only if the current revision is
// still the committed revision and the backup matches its original hash.
func (e *Engine) Rollback(r *Receipt, confirmed bool) error {
	if !confirmed {
		return ErrConfirmation
	}
	if r == nil || r.owner != e {
		return ErrInvalid
	}
	release, err := e.acquire()
	if err != nil {
		return err
	}
	defer release()
	current, info, err := readRegular(e.config)
	if err != nil {
		return err
	}
	if sha256.Sum256(current) != r.after {
		return ErrConflict
	}
	backup, _, err := readRegular(r.backup)
	if err != nil {
		return err
	}
	if sha256.Sum256(backup) != r.before {
		return ErrConflict
	}
	if e.codec.Validate(cloneBytes(backup)) != nil {
		return ErrInvalid
	}
	return e.stageAndReplace(backup, info.Mode(), func(staged []byte) error { return e.codec.Validate(cloneBytes(staged)) }, r.after)
}
