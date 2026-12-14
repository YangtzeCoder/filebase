package fs

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"filebase/internal/model"
)

func TestReadFileRemovesBOMAndPreservesCRLF(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record.json")
	input := append([]byte{0xef, 0xbb, 0xbf}, []byte("{\r\n  \"name\": \"record\"\r\n}\r\n")...)
	if err := os.WriteFile(path, input, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := input[3:]; !bytes.Equal(got, want) {
		t.Fatalf("ReadFile() = %q, want %q", got, want)
	}
}

func TestWriteFileAtomicReplacesAndPreservesMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}

	if err := WriteFileAtomic(path, []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new\n" {
		t.Fatalf("file contents = %q, want %q", got, "new\n")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o640); got != want {
		t.Fatalf("file mode = %04o, want %04o", got, want)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("left temporary files behind: %v", entries)
	}
}

func TestWriteFileAtomicCleansUpAfterReplaceFailure(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "record.json")
	// A regular file cannot replace a non-empty directory.
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	originalPath := filepath.Join(target, "original")
	const original = "existing content\n"
	if err := os.WriteFile(originalPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	err := WriteFileAtomic(target, []byte("replacement\n"), 0o600)
	var renameErr *os.LinkError
	if !errors.As(err, &renameErr) || renameErr.Op != "rename" {
		t.Fatalf("WriteFileAtomic() error = %v, want a rename failure", err)
	}
	got, err := os.ReadFile(originalPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Errorf("original content = %q, want %q", got, original)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(target) {
		t.Errorf("directory entries after failed replacement = %v, want only the original target", entries)
	}
}

func TestDiscoverFiltersAndSortsFiles(t *testing.T) {
	root := t.TempDir()
	for name, contents := range map[string]string{
		"z.json":                          `{}`,
		"a.md":                            "---\n---\n",
		"data/nested/b.yml":               "name: b\n",
		"data/c.toml":                     "name = \"c\"\n",
		".git/ignored.json":               `{}`,
		"node_modules/ignored.json":       `{}`,
		".filebase/config.json":           `{}`,
		"data/.filebase/also-ignored.yml": "name: ignored\n",
		"readme.txt":                      "text",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	files, err := Discover(root, DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(files))
	for i, file := range files {
		got[i] = file.RelativePath
	}
	want := []string{"a.md", "data/c.toml", "data/nested/b.yml", "z.json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discovered paths = %v, want %v", got, want)
	}
	windowsInput := strings.ReplaceAll(root, string(filepath.Separator), `\`)
	if _, err := Discover(windowsInput, DiscoverOptions{}); err != nil {
		t.Fatalf("Discover rejected Windows-style root path %q: %v", windowsInput, err)
	}

	filtered, err := Discover(root, DiscoverOptions{
		Format:  "yaml",
		Include: []string{"data/**/*.yml"},
		Exclude: []string{"**/nested/**"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 0 {
		t.Fatalf("filtered files = %+v, want none", filtered)
	}
}

func TestDiscoverIncludeDoesNotDisableDefaultExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"a.json",
		".git/config.json",
		"node_modules/package.json",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitDir := filepath.Join(root, ".git")
	if err := os.Chmod(gitDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(gitDir, 0o755); err != nil {
			t.Errorf("restore .git permissions: %v", err)
		}
	})

	for _, pattern := range []string{"a.json", "**/*.json"} {
		files, err := Discover(root, DiscoverOptions{Include: []string{pattern}})
		if err != nil {
			t.Errorf("Discover with include %q: %v", pattern, err)
			continue
		}
		if len(files) != 1 || files[0].RelativePath != "a.json" {
			t.Errorf("include %q discovered %+v, want only a.json", pattern, files)
		}
	}
}

func TestDiscoverIncludeCanSelectDefaultExcludedDirectory(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		".git/config.json",
		"node_modules/package.json",
		".filebase/config.json",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for pattern, want := range map[string]string{
		".git/**/*.json":         ".git/config.json",
		"node_modules/**/*.json": "node_modules/package.json",
	} {
		files, err := Discover(root, DiscoverOptions{Include: []string{pattern}})
		if err != nil {
			t.Errorf("Discover with include %q: %v", pattern, err)
			continue
		}
		if len(files) != 1 || files[0].RelativePath != want {
			t.Errorf("explicit include %q discovered %+v, want %s", pattern, files, want)
		}
	}

	insideGit, err := Discover(filepath.Join(root, ".git"), DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(insideGit) != 1 || insideGit[0].RelativePath != "config.json" {
		t.Fatalf("explicit .git root discovered %+v, want config.json", insideGit)
	}
}

func TestDiscoverMaxDepthAndIgnoresSingleFileRoot(t *testing.T) {
	root := t.TempDir()
	filesToCreate := []string{"one.json", "sub/two.json", "sub/deep/three.json"}
	for _, name := range filesToCreate {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	files, err := Discover(root, DiscoverOptions{MaxDepth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].RelativePath != "one.json" {
		t.Fatalf("max_depth=1 files = %+v", files)
	}

	single, err := Discover(filepath.Join(root, "sub/two.json"), DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(single) != 0 {
		t.Fatalf("single-file discover = %+v, want empty", single)
	}
}

func TestDiscoverPrunesExcludedDirectories(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{
		"keep.json",
		"docs/a.md",
		"partial/skip.json",
		"partial/nested/keep.md",
		"workspace/sub/ignored.json",
		"nested/vendor/ignored.json",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		lockedDir := filepath.Join(root, "workspace", "locked")
		if err := os.MkdirAll(lockedDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lockedDir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.Chmod(lockedDir, 0o755); err != nil {
				t.Errorf("restore locked permissions: %v", err)
			}
		})
		if _, err := os.ReadDir(lockedDir); err == nil {
			t.Skip("chmod 0 directory remained readable")
		}
	}

	files, err := Discover(root, DiscoverOptions{
		Exclude: []string{"workspace/**", "**/vendor/**", "partial/*.json", "partial/*"},
	})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, len(files))
	for i, file := range files {
		got[i] = file.RelativePath
	}
	want := []string{"docs/a.md", "keep.json", "partial/nested/keep.md"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("discovered paths = %v, want %v", got, want)
	}
}

func TestDiscoverSkipsSymlinkFileRoot(t *testing.T) {
	target := filepath.Join(t.TempDir(), "record.json")
	if err := os.WriteFile(target, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	files, err := Discover(link, DiscoverOptions{})
	if err != nil || len(files) != 0 {
		t.Fatalf("Discover(%q) = %+v, %v; want no files", link, files, err)
	}
}

func TestDiscoverExcludesFilebaseSymlinkRoots(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, ".filebase", "config.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"format":"json"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dirAlias := filepath.Join(root, "alias")
	if err := os.Symlink(filepath.Dir(config), dirAlias); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	fileAlias := filepath.Join(root, "config.json")
	if err := os.Symlink(config, fileAlias); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{
		dirAlias,
		filepath.Join(dirAlias, "config.json"),
		fileAlias,
	} {
		files, err := Discover(path, DiscoverOptions{})
		if err != nil {
			t.Errorf("Discover(%q): %v", path, err)
			continue
		}
		if len(files) != 0 {
			t.Errorf("Discover(%q) = %+v, want no files", path, files)
		}
	}
}

func TestDiscoverExcludesCaseInsensitiveFilebasePaths(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(root, ".FILEBASE", "config.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"format":"json"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{root, config} {
		files, err := Discover(path, DiscoverOptions{})
		if err != nil {
			t.Errorf("Discover(%q): %v", path, err)
			continue
		}
		if len(files) != 0 {
			t.Errorf("Discover(%q) = %+v, want no files", path, files)
		}
	}
}

func TestDiscoverAllowsNormalRootBehindSymlinkAncestor(t *testing.T) {
	parent := t.TempDir()
	actualRoot := filepath.Join(parent, "project")
	if err := os.Mkdir(actualRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actualRoot, "record.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "parent-alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	files, err := Discover(filepath.Join(alias, "project"), DiscoverOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].RelativePath != "record.json" {
		t.Fatalf("Discover() = %+v, want record.json", files)
	}
}

func TestMetadataAndWithMetadata(t *testing.T) {
	file := File{RelativePath: "data/item.json", Format: FormatJSON}
	data := model.NewOrderedObject()
	data.Set("_path", model.String("payload"))
	data.Set("name", model.String("item"))

	got := file.WithMetadata(*data)
	for key, want := range map[string]string{
		"_path":   "data/item.json",
		"_dir":    "data",
		"_name":   "item.json",
		"_format": "json",
	} {
		value, ok := got.Get(key)
		text, isString := value.StringValue()
		if !ok || !isString || text != want {
			t.Errorf("%s = (%q, %v), want %q", key, text, ok, want)
		}
	}
	if value, ok := data.Get("_path"); !ok || !value.Equal(model.String("payload")) {
		t.Fatal("WithMetadata mutated the original data")
	}
}

func TestDiscoverRejectsInvalidFilters(t *testing.T) {
	root := t.TempDir()
	for _, options := range []DiscoverOptions{
		{Format: "xml"},
		{Include: []string{"["}},
		{MaxDepth: -1},
	} {
		if _, err := Discover(root, options); err == nil {
			t.Errorf("Discover(%+v) succeeded, want validation error", options)
		}
	}
}
