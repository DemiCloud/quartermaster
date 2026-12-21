package kaggle

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Slug returns "kr-" + first 8 hex chars of sha1(script + decimal of now.UnixNano()).
func Slug(script []byte, now time.Time) string {
	h := sha1.New()
	h.Write(script)
	h.Write([]byte(strconv.FormatInt(now.UnixNano(), 10)))
	sum := h.Sum(nil)
	return "kr-" + fmt.Sprintf("%x", sum)[:8]
}

// Username extracts the username from `kaggle config view` output: the last
// whitespace-separated field of the first line containing "username" (case-insensitive).
// Error if no such line or it has fewer than 2 fields.
func Username(configView string) (string, error) {
	lines := strings.Split(configView, "\n")
	for _, line := range lines {
		lowerLine := strings.ToLower(line)
		if strings.Contains(lowerLine, "username") {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				return "", fmt.Errorf("username line has fewer than 2 fields: %q", line)
			}
			return fields[len(fields)-1], nil
		}
	}
	return "", fmt.Errorf("no username line found in config view")
}

// State represents the state of a Kaggle kernel.
type State int

const (
	Running State = iota
	Complete
	Failed
)

// ParseStatus classifies `kaggle kernels status` output, lower-cased: contains "complete" -> Complete;
// else contains "error" or "cancel" -> Failed; else Running.
func ParseStatus(out string) State {
	lowerOut := strings.ToLower(out)
	if strings.Contains(lowerOut, "complete") {
		return Complete
	}
	if strings.Contains(lowerOut, "error") || strings.Contains(lowerOut, "cancel") {
		return Failed
	}
	return Running
}

// Spec represents the specification for a Kaggle kernel.
type Spec struct {
	User, Slug    string
	GPU, Internet bool
	DataDir       string // "" means no dataset
}

// KernelID returns User + "/" + Slug.
func (s Spec) KernelID() string {
	return s.User + "/" + s.Slug
}

// DatasetSlug returns "kr-data-" + Slug, or "" if DataDir is "".
func (s Spec) DatasetSlug() string {
	if s.DataDir == "" {
		return ""
	}
	return "kr-data-" + s.Slug
}

// Stage lays out dir for `kaggle kernels push -p dir`:
//
//	dir/script.py                 the script bytes
//	dir/kernel-metadata.json      json.MarshalIndent(map, "", "  ") of: id (KernelID), title (Slug),
//	                              code_file "script.py", language "python", kernel_type "script",
//	                              is_private true, enable_gpu, enable_internet,
//	                              dataset_sources ([]string; [User/DatasetSlug] if DataDir set, else empty non-nil),
//	                              competition_sources [] and kernel_sources [] (empty non-nil slices)
//
// and, only if DataDir != "":
//
//	dir/data/<name>               a copy of every REGULAR FILE directly in DataDir (no subdirs), same bytes and mode
//	dir/dataset-metadata.json     MarshalIndent of: id (User/DatasetSlug), title (DatasetSlug),
//	                              licenses [{"name":"CC0-1.0"}]
//
// Error if DataDir is set but is not a directory.
func Stage(dir string, script []byte, s Spec) error {
	// Create the main script file
	scriptPath := filepath.Join(dir, "script.py")
	if err := os.WriteFile(scriptPath, script, 0644); err != nil {
		return fmt.Errorf("failed to write script: %w", err)
	}

	// Prepare kernel metadata
	kernelMetadata := map[string]interface{}{
		"id":                  s.KernelID(),
		"title":               s.Slug,
		"code_file":           "script.py",
		"language":            "python",
		"kernel_type":         "script",
		"is_private":          true,
		"enable_gpu":          s.GPU,
		"enable_internet":     s.Internet,
		"dataset_sources":     []string{},
		"competition_sources": []string{},
		"kernel_sources":      []string{},
	}

	if s.DataDir != "" {
		// Verify DataDir is a directory
		fileInfo, err := os.Stat(s.DataDir)
		if err != nil {
			return fmt.Errorf("failed to stat DataDir: %w", err)
		}
		if !fileInfo.IsDir() {
			return fmt.Errorf("DataDir is not a directory: %s", s.DataDir)
		}

		// Create data directory
		dataDirPath := filepath.Join(dir, "data")
		if err := os.MkdirAll(dataDirPath, 0755); err != nil {
			return fmt.Errorf("failed to create data directory: %w", err)
		}

		// Copy regular files from DataDir to data directory
		entries, err := os.ReadDir(s.DataDir)
		if err != nil {
			return fmt.Errorf("failed to read DataDir: %w", err)
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				srcPath := filepath.Join(s.DataDir, entry.Name())
				dstPath := filepath.Join(dataDirPath, entry.Name())
				if err := copyFile(srcPath, dstPath); err != nil {
					return fmt.Errorf("failed to copy file %s: %w", entry.Name(), err)
				}
			}
		}

		// Add dataset source
		datasetID := s.User + "/" + s.DatasetSlug()
		kernelMetadata["dataset_sources"] = []string{datasetID}

		// Create dataset metadata
		datasetMetadata := map[string]interface{}{
			"id":    datasetID,
			"title": s.DatasetSlug(),
			"licenses": []map[string]string{
				{"name": "CC0-1.0"},
			},
		}
		datasetMetadataPath := filepath.Join(dir, "dataset-metadata.json")
		datasetMetadataBytes, err := json.MarshalIndent(datasetMetadata, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to marshal dataset metadata: %w", err)
		}
		if err := os.WriteFile(datasetMetadataPath, datasetMetadataBytes, 0644); err != nil {
			return fmt.Errorf("failed to write dataset metadata: %w", err)
		}
	}

	// Write kernel metadata
	kernelMetadataPath := filepath.Join(dir, "kernel-metadata.json")
	kernelMetadataBytes, err := json.MarshalIndent(kernelMetadata, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal kernel metadata: %w", err)
	}
	if err := os.WriteFile(kernelMetadataPath, kernelMetadataBytes, 0644); err != nil {
		return fmt.Errorf("failed to write kernel metadata: %w", err)
	}

	return nil
}

// copyFile copies a file from src to dst preserving the mode.
func copyFile(src, dst string) error {
	srcFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	dstFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer dstFile.Close()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return err
	}

	// Copy file mode
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	return os.Chmod(dst, srcInfo.Mode())
}
