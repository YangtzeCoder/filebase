package fs

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Format identifies a supported structured text format.
type Format string

const (
	FormatJSON     Format = "json"
	FormatMarkdown Format = "md-frontmatter"
	FormatYAML     Format = "yaml"
	FormatTOML     Format = "toml"
)

// File describes one discovered structured text file.
type File struct {
	Path         string
	RelativePath string
	Format       Format
}

// DiscoverOptions controls file discovery and filtering.
type DiscoverOptions struct {
	Format   string
	Include  []string
	Exclude  []string
	MaxDepth int
}

// Discover returns supported files beneath root in stable POSIX path order.
func Discover(root string, options DiscoverOptions) ([]File, error) {
	if root == "" {
		return nil, fmt.Errorf("root path is empty")
	}
	if err := ValidateDiscoveryOptions(options); err != nil {
		return nil, err
	}

	absoluteRoot, err := filepath.Abs(filepath.Clean(NormalizePath(root)))
	if err != nil {
		return nil, fmt.Errorf("resolve root %q: %w", root, err)
	}
	info, err := os.Lstat(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("inspect root %q: %w", root, err)
	}
	if !info.IsDir() {
		return []File{}, nil
	}
	if insideFilebaseDir(absoluteRoot) {
		return []File{}, nil
	}
	resolvedRoot, err := filepath.EvalSymlinks(absoluteRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve root symlinks %q: %w", root, err)
	}
	if insideFilebaseDir(resolvedRoot) {
		return []File{}, nil
	}

	files := make([]File, 0)
	err = filepath.WalkDir(absoluteRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("scan %q: %w", path, walkErr)
		}
		if path == absoluteRoot {
			return nil
		}
		relative, err := filepath.Rel(absoluteRoot, path)
		if err != nil {
			return fmt.Errorf("make path relative for %q: %w", path, err)
		}
		relative = filepath.ToSlash(relative)
		if isFilebaseRelativePath(relative) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		depth := strings.Count(relative, "/") + 1
		if entry.IsDir() {
			if isDefaultExcludedDir(entry.Name()) && !includeTargetsDefaultExcludedDir(options.Include, relative) {
				return filepath.SkipDir
			}
			if isExcludedDir(options.Exclude, relative) {
				return filepath.SkipDir
			}
			if options.MaxDepth > 0 && depth >= options.MaxDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		file, ok := makeFile(path, relative, options)
		if ok {
			files = append(files, file)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].RelativePath < files[j].RelativePath
	})
	return files, nil
}

// ValidateDiscoveryOptions checks filters without scanning the target directory.
func ValidateDiscoveryOptions(options DiscoverOptions) error {
	if options.MaxDepth < 0 {
		return fmt.Errorf("max_depth cannot be negative")
	}
	if err := validateFormatFilter(options.Format); err != nil {
		return err
	}
	if err := validatePatterns(options.Include); err != nil {
		return fmt.Errorf("invalid include pattern: %w", err)
	}
	if err := validatePatterns(options.Exclude); err != nil {
		return fmt.Errorf("invalid exclude pattern: %w", err)
	}
	return nil
}

// NormalizePath accepts either slash style and converts it to the host path convention.
func NormalizePath(path string) string {
	return filepath.FromSlash(strings.ReplaceAll(path, "\\", "/"))
}

func makeFile(path, relative string, options DiscoverOptions) (File, bool) {
	format, ok := formatForPath(path)
	if !ok || !formatMatches(options.Format, format) {
		return File{}, false
	}
	relative = filepath.ToSlash(relative)
	if !matchesAny(options.Include, relative, len(options.Include) == 0) {
		return File{}, false
	}
	if matchesAny(options.Exclude, relative, false) {
		return File{}, false
	}
	return File{Path: path, RelativePath: relative, Format: format}, true
}

func formatForPath(path string) (Format, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".json":
		return FormatJSON, true
	case ".md":
		return FormatMarkdown, true
	case ".yaml", ".yml":
		return FormatYAML, true
	case ".toml":
		return FormatTOML, true
	default:
		return "", false
	}
}

func formatMatches(filter string, format Format) bool {
	switch strings.ToLower(filter) {
	case "", "all":
		return true
	case "md":
		return format == FormatMarkdown
	case "yaml":
		return format == FormatYAML
	default:
		return string(format) == strings.ToLower(filter)
	}
}

func validateFormatFilter(filter string) error {
	switch strings.ToLower(filter) {
	case "", "all", "json", "md", "yaml", "toml":
		return nil
	default:
		return fmt.Errorf("unsupported format %q", filter)
	}
}

func validatePatterns(patterns []string) error {
	for _, pattern := range patterns {
		if pattern == "" {
			return fmt.Errorf("glob pattern cannot be empty")
		}
		if _, err := doublestar.Match(pattern, ""); err != nil {
			return fmt.Errorf("%q: %w", pattern, err)
		}
	}
	return nil
}

func matchesAny(patterns []string, path string, defaultValue bool) bool {
	if len(patterns) == 0 {
		return defaultValue
	}
	for _, pattern := range patterns {
		matched, err := doublestar.Match(pattern, path)
		if err == nil && matched {
			return true
		}
	}
	return false
}

func isDefaultExcludedDir(name string) bool {
	return name == ".git" || name == "node_modules"
}

func isExcludedDir(patterns []string, relative string) bool {
	for _, pattern := range patterns {
		if pattern == "**" {
			return true
		}
		prefix, ok := excludeDirPrefix(pattern)
		if !ok || prefix == "" {
			continue
		}
		if prefix == "**" {
			return true
		}
		matched, err := doublestar.Match(prefix, relative)
		if err == nil && matched {
			return true
		}
	}
	return false
}

func excludeDirPrefix(pattern string) (string, bool) {
	trimmed := pattern
	matched := false
	for strings.HasSuffix(trimmed, "/**") {
		candidate := strings.TrimSuffix(trimmed, "/**")
		if hasTrailingOddBackslashes(candidate) {
			break
		}
		trimmed = candidate
		matched = true
	}
	return trimmed, matched
}

func hasTrailingOddBackslashes(text string) bool {
	count := 0
	for i := len(text) - 1; i >= 0 && text[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func includeTargetsDefaultExcludedDir(patterns []string, relativePath string) bool {
	pathSegments := strings.Split(relativePath, "/")
	name := pathSegments[len(pathSegments)-1]
	for _, pattern := range patterns {
		patternSegments := strings.Split(pattern, "/")
		for i, segment := range patternSegments {
			if segment == name {
				prefix := strings.Join(patternSegments[:i+1], "/")
				matched, err := doublestar.Match(prefix, relativePath)
				if err == nil && matched {
					return true
				}
			}
		}
	}
	return false
}

func isFilebaseRelativePath(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if strings.EqualFold(part, ".filebase") {
			return true
		}
	}
	return false
}

func insideFilebaseDir(path string) bool {
	for current := filepath.Clean(path); ; current = filepath.Dir(current) {
		if strings.EqualFold(filepath.Base(current), ".filebase") {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
	}
}
