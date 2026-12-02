package sources

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// DotEnvSource loads configuration from a .env file (KEY=VALUE lines).
type DotEnvSource struct {
	path string
}

// NewDotEnvSource creates a new DotEnvSource for the given file path.
func NewDotEnvSource(path string) *DotEnvSource {
	return &DotEnvSource{path: path}
}

// Load reads the .env file and returns configuration as a nested map.
// Keys are normalized like EnvSource: underscores become dots and keys are lowercased.
func (d *DotEnvSource) Load() (map[string]any, error) {
	f, err := os.Open(d.path)
	if err != nil {
		return nil, fmt.Errorf("opening .env file %s: %w", d.path, err)
	}
	defer f.Close()

	out := make(map[string]any)
	scanner := bufio.NewScanner(f)
	for lineNum := 1; scanner.Scan(); lineNum++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok || strings.Contains(key, "#") {
			continue
		}
		value, err := parseDotEnvValue(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("reading .env file %s at line %d: %w", d.path, lineNum, err)
		}
		dotKey := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", "."))
		setNestedValue(out, strings.Split(dotKey, "."), value)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("reading .env file %s: %w", d.path, err)
	}
	return out, nil
}

func parseDotEnvValue(value string) (string, error) {
	var quote byte
	start := 0
	if len(value) > 0 && (value[0] == '\'' || value[0] == '"') {
		quote = value[0]
		start = 1
	}
	for i := start; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			i++
			continue
		}
		if quote == 0 && value[i] == '#' {
			return unescapeValue(strings.TrimSpace(value[:i])), nil
		}
		if quote != 0 && value[i] == quote {
			tail := strings.TrimSpace(value[i+1:])
			if tail != "" && !strings.HasPrefix(tail, "#") {
				return "", fmt.Errorf("unexpected text after quoted value")
			}
			return unescapeValue(value[start:i]), nil
		}
	}
	if quote != 0 {
		return "", fmt.Errorf("unclosed quoted value")
	}
	return unescapeValue(value), nil
}

var dotEnvEscapes = strings.NewReplacer(
	"\\n", "\n",
	"\\r", "\r",
	"\\t", "\t",
	"\\#", "#",
	"\\\\", "\\",
)

func unescapeValue(value string) string {
	return dotEnvEscapes.Replace(value)
}
