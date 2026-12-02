package sources

import (
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// FileSource represents a source that loads configuration from a file.
type FileSource struct {
	path string
}

// NewFileSource creates a new FileSource instance.
func NewFileSource(path string) *FileSource {
	return &FileSource{path: path}
}

// Load loads the configuration from the file.
func (f *FileSource) Load() (map[string]any, error) {
	file, err := os.Open(f.path)
	if err != nil {
		return nil, fmt.Errorf("opening file %s: %w", f.path, err)
	}

	defer file.Close()
	decoder := yaml.NewDecoder(file)
	var out map[string]any
	if err := decoder.Decode(&out); err == io.EOF {
		return nil, nil
	} else if err != nil {
		return nil, fmt.Errorf("decoding YAML from %s: %w", f.path, err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return nil, fmt.Errorf("decoding YAML from %s: %w", f.path, err)
		}
		return nil, fmt.Errorf("expected a single YAML document in %s", f.path)
	}
	return out, nil
}
