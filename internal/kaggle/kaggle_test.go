package kaggle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlug(t *testing.T) {
	script := []byte("print('hello world')")
	now := time.Unix(1234567890, 0)

	slug := Slug(script, now)
	expectedPrefix := "kr-"
	if !strings.HasPrefix(slug, expectedPrefix) {
		t.Errorf("Slug should start with %q, got %q", expectedPrefix, slug)
	}

	// Test stability - same inputs should produce same output
	slug2 := Slug(script, now)
	if slug != slug2 {
		t.Errorf("Slug should be stable: %q != %q", slug, slug2)
	}

	// Test that different inputs produce different outputs
	script2 := []byte("print('goodbye world')")
	slug3 := Slug(script2, now)
	if slug == slug3 {
		t.Errorf("Different scripts should produce different slugs: %q == %q", slug, slug3)
	}

	// Test that different times produce different outputs
	now2 := time.Unix(1234567891, 0)
	slug4 := Slug(script, now2)
	if slug == slug4 {
		t.Errorf("Different times should produce different slugs: %q == %q", slug, slug4)
	}
}

func TestUsername(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{
			name:     "found username",
			input:    "Username: demicloud\nAPI key: abc123",
			expected: "demicloud",
			wantErr:  false,
		},
		{
			name:     "case insensitive",
			input:    "USERNAME: demicloud\nAPI key: abc123",
			expected: "demicloud",
			wantErr:  false,
		},
		{
			name:    "missing username",
			input:   "API key: abc123\nuser: nobody",
			wantErr: true,
		},
		{
			name:    "username line with only one field",
			input:   "Username:\nAPI key: abc123",
			wantErr: true,
		},
		{
			name:     "multiple lines, first username found",
			input:    "API key: abc123\nUsername: demicloud\nUsername: anotheruser",
			expected: "demicloud",
			wantErr:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Username(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("Username() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if result != tt.expected {
				t.Errorf("Username() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestParseStatus(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected State
	}{
		{
			name:     "complete status",
			input:    "Complete",
			expected: Complete,
		},
		{
			name:     "complete case insensitive",
			input:    "COMPLETE",
			expected: Complete,
		},
		{
			name:     "error status",
			input:    "Error occurred",
			expected: Failed,
		},
		{
			name:     "cancel status",
			input:    "Canceling job",
			expected: Failed,
		},
		{
			name:     "running status",
			input:    "Running job",
			expected: Running,
		},
		{
			name:     "empty string",
			input:    "",
			expected: Running,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ParseStatus(tt.input)
			if result != tt.expected {
				t.Errorf("ParseStatus() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestStage(t *testing.T) {
	script := []byte("print('hello world')")
	spec := Spec{
		User:     "demicloud",
		Slug:     "test-slug",
		GPU:      true,
		Internet: false,
		DataDir:  "",
	}

	tempDir := t.TempDir()
	err := Stage(tempDir, script, spec)
	if err != nil {
		t.Fatalf("Stage failed: %v", err)
	}

	// Check that script.py was created
	scriptPath := filepath.Join(tempDir, "script.py")
	if _, err := os.Stat(scriptPath); os.IsNotExist(err) {
		t.Errorf("script.py was not created")
	}
	content, _ := os.ReadFile(scriptPath)
	if string(content) != string(script) {
		t.Errorf("script.py content mismatch")
	}

	// Check that kernel-metadata.json was created
	kernelMetadataPath := filepath.Join(tempDir, "kernel-metadata.json")
	if _, err := os.Stat(kernelMetadataPath); os.IsNotExist(err) {
		t.Errorf("kernel-metadata.json was not created")
	}

	// Check the contents of kernel metadata
	kernelMetadataContent, _ := os.ReadFile(kernelMetadataPath)
	expectedKernelMetadata := `{
  "code_file": "script.py",
  "competition_sources": [],
  "dataset_sources": [],
  "enable_gpu": true,
  "enable_internet": false,
  "id": "demicloud/test-slug",
  "is_private": true,
  "kernel_sources": [],
  "kernel_type": "script",
  "language": "python",
  "title": "test-slug"
}`
	if string(kernelMetadataContent) != expectedKernelMetadata {
		t.Errorf("kernel-metadata.json content mismatch")
	}

	// Test with DataDir
	specWithData := Spec{
		User:     "demicloud",
		Slug:     "test-slug",
		GPU:      false,
		Internet: true,
		DataDir:  filepath.Join(tempDir, "data"),
	}

	// Create test data directory and file
	dataDir := specWithData.DataDir
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatalf("Failed to create data dir: %v", err)
	}
	testFile := filepath.Join(dataDir, "test.txt")
	if err := os.WriteFile(testFile, []byte("test content"), 0644); err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	// Create a subdirectory in data dir (should be ignored)
	subDir := filepath.Join(dataDir, "subdir")
	if err := os.MkdirAll(subDir, 0755); err != nil {
		t.Fatalf("Failed to create sub directory: %v", err)
	}
	subFile := filepath.Join(subDir, "subfile.txt")
	if err := os.WriteFile(subFile, []byte("sub content"), 0644); err != nil {
		t.Fatalf("Failed to create sub file: %v", err)
	}

	tempDir2 := t.TempDir()
	err = Stage(tempDir2, script, specWithData)
	if err != nil {
		t.Fatalf("Stage with DataDir failed: %v", err)
	}

	// Check that data directory was created and files copied
	dataPath := filepath.Join(tempDir2, "data")
	if _, err := os.Stat(dataPath); os.IsNotExist(err) {
		t.Errorf("data directory was not created")
	}

	// Check that test.txt was copied
	testFilePath := filepath.Join(dataPath, "test.txt")
	if _, err := os.Stat(testFilePath); os.IsNotExist(err) {
		t.Errorf("test.txt was not copied to data directory")
	}

	// Check that subdirectory was ignored
	subDirPath := filepath.Join(dataPath, "subdir")
	if _, err := os.Stat(subDirPath); !os.IsNotExist(err) {
		t.Errorf("subdirectory should have been ignored")
	}

	// Check that dataset-metadata.json was created
	datasetMetadataPath := filepath.Join(tempDir2, "dataset-metadata.json")
	if _, err := os.Stat(datasetMetadataPath); os.IsNotExist(err) {
		t.Errorf("dataset-metadata.json was not created")
	}

	// Check the contents of dataset metadata
	datasetMetadataContent, _ := os.ReadFile(datasetMetadataPath)
	expectedDatasetMetadata := `{
  "id": "demicloud/kr-data-test-slug",
  "licenses": [
    {
      "name": "CC0-1.0"
    }
  ],
  "title": "kr-data-test-slug"
}`
	if string(datasetMetadataContent) != expectedDatasetMetadata {
		t.Errorf("dataset-metadata.json content mismatch")
	}

	// Check that kernel metadata was updated with dataset source
	kernelMetadataPath2 := filepath.Join(tempDir2, "kernel-metadata.json")
	kernelMetadataContent2, _ := os.ReadFile(kernelMetadataPath2)
	var km struct {
		DatasetSources []string `json:"dataset_sources"`
	}
	if err := json.Unmarshal(kernelMetadataContent2, &km); err != nil {
		t.Fatalf("kernel metadata is not JSON: %v", err)
	}
	if len(km.DatasetSources) != 1 || km.DatasetSources[0] != "demicloud/kr-data-test-slug" {
		t.Errorf("dataset_sources = %v, want [demicloud/kr-data-test-slug]", km.DatasetSources)
	}

	// Test error case - DataDir is not a directory
	badSpec := Spec{
		User:    "demicloud",
		Slug:    "test-slug",
		DataDir: "/not/a/directory",
	}
	err = Stage(t.TempDir(), script, badSpec)
	if err == nil {
		t.Errorf("Stage should have failed with non-directory DataDir")
	}
}
