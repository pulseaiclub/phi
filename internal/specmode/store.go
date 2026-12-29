package specmode

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SpecStatus is the durable lifecycle state of a saved specification.
type SpecStatus string

const (
	SpecStatusDraft    SpecStatus = "draft"
	SpecStatusApproved SpecStatus = "approved"
	SpecStatusRejected SpecStatus = "rejected"
)

// SpecRecord contains lifecycle metadata. The Markdown file remains the source
// of truth for the specification body.
type SpecRecord struct {
	ID                      string     `json:"id"`
	Title                   string     `json:"title"`
	Path                    string     `json:"path"`
	RelativePath            string     `json:"relative_path"`
	DraftSessionID          string     `json:"draft_session_id"`
	ImplementationSessionID string     `json:"implementation_session_id,omitempty"`
	Status                  SpecStatus `json:"status"`
	RejectionReason         string     `json:"rejection_reason,omitempty"`
	UpdatedAt               time.Time  `json:"updated_at"`
}

// SpecStore serializes lifecycle changes for one workspace.
type SpecStore struct {
	workspaceRoot string
	mu            sync.Mutex
}

func NewSpecStore(workspaceRoot string) *SpecStore {
	return &SpecStore{workspaceRoot: workspaceRoot}
}

// RegisterDraft records a newly saved draft.
func (s *SpecStore) RegisterDraft(saved SavedSpec, draftSessionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(draftSessionID) == "" {
		return errors.New("draft session ID is required")
	}
	if err := validateID(saved.ID); err != nil {
		return err
	}
	_, path, err := LoadSpecFile(s.workspaceRoot, saved.Path)
	if err != nil {
		return fmt.Errorf("register spec %q: spec file is unavailable: %w", saved.ID, err)
	}
	_, relative, err := s.specPath(path)
	if err != nil {
		return fmt.Errorf("register spec %q: %w", saved.ID, err)
	}
	if filepath.Base(path) != saved.ID+".md" {
		return fmt.Errorf("register spec %q: file path does not match spec ID", saved.ID)
	}
	if saved.RelativePath != "" && filepath.ToSlash(saved.RelativePath) != relative {
		return fmt.Errorf("register spec %q: relative path does not match file path", saved.ID)
	}
	dir, err := openSpecDir(s.workspaceRoot, true)
	if err != nil {
		return fmt.Errorf("register spec metadata: %w", err)
	}
	defer dir.Close()
	if existing, err := readRecord(dir, saved.ID); err == nil {
		if existing.Status != SpecStatusDraft {
			return fmt.Errorf("spec %q already has status %s", saved.ID, existing.Status)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	record := SpecRecord{
		ID:             saved.ID,
		Title:          saved.Title,
		Path:           path,
		RelativePath:   relative,
		DraftSessionID: strings.TrimSpace(draftSessionID),
		Status:         SpecStatusDraft,
		UpdatedAt:      time.Now().UTC(),
	}
	return writeRecord(dir, record)
}

// Load reads metadata by spec ID or Markdown file path.
func (s *SpecStore) Load(id string) (SpecRecord, error) {
	if strings.HasSuffix(strings.TrimSpace(id), ".md") || strings.ContainsAny(strings.TrimSpace(id), `/\\`) {
		return s.LoadByPath(id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateID(id); err != nil {
		return SpecRecord{}, err
	}
	dir, err := openSpecDir(s.workspaceRoot, false)
	if err != nil {
		return SpecRecord{}, fmt.Errorf("spec metadata for %q is unavailable: %w", id, err)
	}
	defer dir.Close()
	record, err := readRecord(dir, id)
	if err != nil {
		return SpecRecord{}, err
	}
	return record, nil
}

// LoadByPath reads metadata for a Markdown file inside .phi/specs.
func (s *SpecStore) LoadByPath(path string) (SpecRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, relative, err := s.specPath(path)
	if err != nil {
		return SpecRecord{}, err
	}
	name := filepath.Base(filepath.FromSlash(relative))
	if filepath.Ext(name) != ".md" {
		return SpecRecord{}, fmt.Errorf("spec file must be Markdown inside %s: %s", SpecDirName, path)
	}
	id := strings.TrimSuffix(name, ".md")
	if err := validateID(id); err != nil {
		return SpecRecord{}, fmt.Errorf("spec metadata path %q: %w", path, err)
	}
	dir, err := openSpecDir(s.workspaceRoot, false)
	if err != nil {
		return SpecRecord{}, fmt.Errorf("spec metadata for %q is unavailable: %w", relative, err)
	}
	defer dir.Close()
	record, err := readRecord(dir, id)
	if err != nil {
		return SpecRecord{}, err
	}
	if record.RelativePath != relative {
		return SpecRecord{}, fmt.Errorf("spec metadata for %q does not match the requested file", path)
	}
	return record, nil
}

// LoadFilePath is an explicit alias for callers that prefer the longer name.
func (s *SpecStore) LoadFilePath(path string) (SpecRecord, error) { return s.LoadByPath(path) }

// Approve transitions a draft to approved. Approval is idempotent.
func (s *SpecStore) Approve(id, implementationSessionID string) (SpecRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateID(id); err != nil {
		return SpecRecord{}, err
	}
	implementationSessionID = strings.TrimSpace(implementationSessionID)
	if implementationSessionID == "" {
		return SpecRecord{}, errors.New("implementation session ID is required")
	}
	dir, err := openSpecDir(s.workspaceRoot, false)
	if err != nil {
		return SpecRecord{}, fmt.Errorf("approve spec %q: %w", id, err)
	}
	defer dir.Close()
	record, err := readRecord(dir, id)
	if err != nil {
		return SpecRecord{}, err
	}
	switch record.Status {
	case SpecStatusApproved:
		return record, nil
	case SpecStatusRejected:
		return SpecRecord{}, fmt.Errorf("spec %q is rejected and cannot be approved", id)
	case SpecStatusDraft:
		record.Status = SpecStatusApproved
		record.ImplementationSessionID = implementationSessionID
		record.RejectionReason = ""
		record.UpdatedAt = time.Now().UTC()
		if err := writeRecord(dir, record); err != nil {
			return SpecRecord{}, err
		}
		return record, nil
	default:
		return SpecRecord{}, fmt.Errorf("spec %q has invalid status %q", id, record.Status)
	}
}

// Reject transitions a draft to rejected. Rejected and approved records cannot
// be changed by this operation.
func (s *SpecStore) Reject(id, reason string) (SpecRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := validateID(id); err != nil {
		return SpecRecord{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return SpecRecord{}, errors.New("rejection reason is required")
	}
	dir, err := openSpecDir(s.workspaceRoot, false)
	if err != nil {
		return SpecRecord{}, fmt.Errorf("reject spec %q: %w", id, err)
	}
	defer dir.Close()
	record, err := readRecord(dir, id)
	if err != nil {
		return SpecRecord{}, err
	}
	if record.Status != SpecStatusDraft {
		return SpecRecord{}, fmt.Errorf("spec %q is %s and cannot be rejected", id, record.Status)
	}
	record.Status = SpecStatusRejected
	record.RejectionReason = reason
	record.UpdatedAt = time.Now().UTC()
	if err := writeRecord(dir, record); err != nil {
		return SpecRecord{}, err
	}
	return record, nil
}

func validateID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" || id == "." || id == ".." || filepath.Base(id) != id || strings.ContainsAny(id, `/\\`) {
		return fmt.Errorf("invalid spec ID %q", id)
	}
	return nil
}

func (s *SpecStore) specPath(path string) (string, string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", "", errors.New("spec file path is required")
	}
	dir, err := openSpecDir(s.workspaceRoot, false)
	if err != nil {
		return "", "", fmt.Errorf("spec file path must be inside %s: %w", SpecDirName, err)
	}
	defer dir.Close()
	base := filepath.FromSlash(SpecDirName)
	if filepath.IsAbs(path) {
		base = dir.Name()
	}
	name, err := filepath.Rel(base, path)
	if err != nil || !filepath.IsLocal(name) || name == "." {
		return "", "", fmt.Errorf("spec file must be inside %s: %s", SpecDirName, path)
	}
	return filepath.Join(dir.Name(), name), filepath.ToSlash(filepath.Join(SpecDirName, name)), nil
}

func readRecord(dir *os.Root, id string) (SpecRecord, error) {
	data, err := dir.ReadFile(id + ".json")
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return SpecRecord{}, fmt.Errorf(
				"spec metadata is missing for %q; register the draft before changing its status: %w",
				id,
				os.ErrNotExist,
			)
		}
		return SpecRecord{}, fmt.Errorf("read spec metadata for %q: %w", id, err)
	}
	var record SpecRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return SpecRecord{}, fmt.Errorf("parse spec metadata for %q: %w", id, err)
	}
	if record.ID != id || record.Status == "" {
		return SpecRecord{}, fmt.Errorf("spec metadata for %q is invalid", id)
	}
	return record, nil
}

func writeRecord(dir *os.Root, record SpecRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode spec metadata for %q: %w", record.ID, err)
	}
	name := fmt.Sprintf(".%s.json.tmp-%d", record.ID, time.Now().UnixNano())
	file, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create temporary spec metadata for %q: %w", record.ID, err)
	}
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = dir.Remove(name)
		return fmt.Errorf("write temporary spec metadata for %q: %w", record.ID, err)
	}
	if err := dir.Rename(name, record.ID+".json"); err != nil {
		_ = dir.Remove(name)
		return fmt.Errorf("replace spec metadata for %q: %w", record.ID, err)
	}
	return nil
}
