package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// These checks cover repository rules that doc_contract_test.go does not:
// what Git is allowed to track, which build assets must exist, which glossary
// vocabulary is banned in code, whether a skill points at a skill that is not
// installed, and whether the ADR index still matches the ADR files.

func trackedFiles(t *testing.T) []string {
	t.Helper()
	out, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("git is unavailable, so tracking rules cannot be checked: %v", err)
	}
	var files []string
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			files = append(files, path)
		}
	}
	return files
}

// TestTrackedFilesStaySourceAndReadme is the executable form of the repository
// policy the prose used to get wrong: agent text and plans are local, and a
// commit carries source, release infrastructure and the README only.
func TestTrackedFilesStaySourceAndReadme(t *testing.T) {
	allowedRoot := map[string]bool{
		"README.md": true, "LICENSE": true, ".gitattributes": true, ".gitignore": true,
		"go.mod": true, "go.sum": true,
	}
	allowedDirs := []string{"internal/", "acceptance/", ".github/"}
	for _, file := range trackedFiles(t) {
		if allowedRoot[file] || strings.HasSuffix(file, ".go") {
			continue
		}
		allowed := false
		for _, prefix := range allowedDirs {
			if strings.HasPrefix(file, prefix) {
				allowed = true
				break
			}
		}
		if !allowed {
			t.Errorf("%s is tracked; this repository tracks source, release infrastructure and README.md only", file)
		}
	}
}

func TestRequiredBuildAssetsAreTracked(t *testing.T) {
	tracked := map[string]bool{}
	for _, file := range trackedFiles(t) {
		tracked[file] = true
	}
	for _, want := range []string{
		"README.md", "LICENSE", "go.mod", "go.sum",
		".github/workflows/ci.yml", ".github/workflows/release.yml",
	} {
		if !tracked[want] {
			t.Errorf("%s must stay tracked: build and release read it", want)
		}
	}
}

// TestGlossaryBannedVocabularyKeepsOutOfCode turns the glossary's "_Avoid_"
// lines into a lint. config-template stays exempt because it names the legacy
// file the migration reads.
func TestGlossaryBannedVocabularyKeepsOutOfCode(t *testing.T) {
	content, err := os.ReadFile("CONTEXT.md")
	if err != nil {
		t.Skip("no glossary in this checkout")
	}
	exempt := map[string]bool{"config-template": true, "config-template.yaml": true}
	banned := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		value, ok := strings.CutPrefix(line, "_Avoid_:")
		if !ok {
			continue
		}
		for _, term := range strings.Split(value, ",") {
			if term = strings.TrimSpace(term); term != "" && !exempt[term] {
				banned[term] = true
			}
		}
	}
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	internal, err := filepath.Glob(filepath.Join("internal", "*", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range append(sources, internal...) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("read %s: %v", path, err)
			continue
		}
		for term := range banned {
			if strings.Contains(string(body), term) {
				t.Errorf("%s uses %q, which CONTEXT.md marks as the wrong name", path, term)
			}
		}
	}
}

// TestSkillsReferenceOnlyInstalledSkills fails an instruction that can never be
// followed: a skill telling the agent to load a skill this repository does not
// ship. It catches removed kit members and renamed skills.
func TestSkillsReferenceOnlyInstalledSkills(t *testing.T) {
	root := filepath.Join(".agents", "skills")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skip("no shared skills in this checkout")
	}
	installed := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			installed[entry.Name()] = true
		}
	}
	patterns := []*regexp.Regexp{
		regexp.MustCompile(`Skill tool (?:twice, )?with "([a-z0-9-]+)"`),
		regexp.MustCompile(`Skill tool twice, for "([a-z0-9-]+)" and "([a-z0-9-]+)"`),
		regexp.MustCompile("`([a-z0-9-]+)` skill"),
	}
	for skill := range installed {
		body, err := os.ReadFile(filepath.Join(root, skill, "SKILL.md"))
		if err != nil {
			continue
		}
		for _, pattern := range patterns {
			for _, match := range pattern.FindAllStringSubmatch(string(body), -1) {
				for _, ref := range match[1:] {
					if ref == "" || ref == skill || installed[ref] {
						continue
					}
					t.Errorf("skill %q points at skill %q, which is not installed", skill, ref)
				}
			}
		}
	}
}

func TestADRIndexMatchesFiles(t *testing.T) {
	dir := filepath.Join("doc", "adr")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skip("no ADR directory in this checkout")
	}
	files := map[string]bool{}
	for _, entry := range entries {
		if name := entry.Name(); name != "README.md" && strings.HasSuffix(name, ".md") {
			files[name] = true
		}
	}
	index, err := os.Open(filepath.Join(dir, "README.md"))
	if err != nil {
		t.Fatalf("read ADR index: %v", err)
	}
	defer index.Close()
	listed := map[string]bool{}
	link := regexp.MustCompile(`\(\./([0-9]{4}-[a-z0-9-]+\.md)\)`)
	scanner := bufio.NewScanner(index)
	for scanner.Scan() {
		for _, match := range link.FindAllStringSubmatch(scanner.Text(), -1) {
			listed[match[1]] = true
		}
	}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !listed[name] {
			t.Errorf("doc/adr/%s is missing from doc/adr/README.md", name)
		}
	}
	for name := range listed {
		if !files[name] {
			t.Errorf("doc/adr/README.md links %s, which does not exist", name)
		}
	}
}
