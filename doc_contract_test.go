package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/heihei0299/mihomo-manage/internal/cli"
	"github.com/heihei0299/mihomo-manage/internal/platform"
)

// These budgets cap the prose an agent must load before it can work. Raise them
// only together with a reason in the commit that does it.
const (
	instructionBudgetBytes = 6000
	docBudgetBytes         = 32000
)

// instructionDocs are the unstructured files an agent reads as policy: project
// instructions, the glossary, and every skill body and reference.
func instructionDocs(t *testing.T) []string {
	t.Helper()
	files := []string{"AGENTS.md", "CONTEXT.md", "MISSION.md", "RESOURCES.md"}
	for _, dir := range []string{".agents/skills", ".opencode", ".pi"} {
		_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".md") {
				return nil
			}
			files = append(files, path)
			return nil
		})
	}
	var present []string
	for _, file := range files {
		if _, err := os.Stat(file); err == nil {
			present = append(present, file)
		}
	}
	if len(present) == 0 {
		t.Skip("no instruction documents in this checkout")
	}
	return present
}

func docFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	_ = filepath.WalkDir("doc", func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".md") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files
}

var repoPathExt = map[string]bool{
	".md": true, ".go": true, ".json": true, ".jsonc": true, ".yaml": true,
	".yml": true, ".txt": true, ".js": true, ".sh": true, ".html": true,
}

// repoPathTokens returns backticked spans that look like repository paths.
// policyDocs are the project-specific documents: they describe this checkout,
// so a path in them must resolve. Third-party skill bodies are excluded because
// they legitimately describe the layout a project would create.
func policyDocs(t *testing.T) []string {
	t.Helper()
	candidates := append([]string{"AGENTS.md", "CONTEXT.md", "MISSION.md", "RESOURCES.md", "PROJECT.md"}, docFiles(t)...)
	var present []string
	for _, file := range candidates {
		if _, err := os.Stat(file); err == nil {
			present = append(present, file)
		}
	}
	return present
}

func repoPathTokens(t *testing.T, file, content string) []string {
	t.Helper()
	spans := backtickSpans.FindAllString(content, -1)
	var tokens []string
	for _, span := range spans {
		token := strings.TrimSuffix(strings.TrimPrefix(span, "`"), "`")
		token = strings.Trim(token, ".,;:()")
		if !looksLikeRepoPath(token) {
			continue
		}
		tokens = append(tokens, token)
	}
	return tokens
}

func looksLikeRepoPath(token string) bool {
	switch {
	case token == "":
		return false
	case strings.Contains(token, "://"):
		return false
	case strings.ContainsAny(token, " <>{}*$~="):
		return false
	case strings.HasPrefix(token, "-"), strings.HasPrefix(token, "/"):
		return false
	case strings.HasPrefix(token, "$"):
		return false
	case !strings.Contains(token, "/"):
		// A bare filename is as likely to be a runtime path as a source file.
		return false
	case strings.Contains(strings.SplitN(token, "/", 2)[0], "."):
		// Import paths, domains and org/repo pairs are not checkout paths.
		return false
	}
	return true
}

var lineSuffix = regexp.MustCompile(`:[0-9]+(-[0-9]+)?$`)

func stripLineSuffix(token string) string {
	return lineSuffix.ReplaceAllString(token, "")
}

// rootedInRepo reports whether the token's first segment is a directory of this
// checkout, which is what separates a broken repository reference from a path
// that only exists at runtime.
func rootedInRepo(token string) bool {
	segment := strings.SplitN(token, "/", 2)[0]
	info, err := os.Stat(segment)
	return err == nil && info.IsDir()
}

var backtickSpans = regexp.MustCompile("`[^`\n]+`")

// TestInstructionDocsReferenceExistingPaths stops a foreign or stale document
// from shipping paths this repository does not have.
func TestInstructionDocsReferenceExistingPaths(t *testing.T) {
	for _, file := range policyDocs(t) {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, token := range repoPathTokens(t, file, string(content)) {
			target := stripLineSuffix(token)
			if !rootedInRepo(target) {
				continue
			}
			if existsRelative(file, target) {
				continue
			}
			t.Errorf("%s references %q, which does not exist", file, target)
		}
	}
}

// existsRelative resolves a documented path against the document's own
// directory first, then against the repository root.
func existsRelative(document, token string) bool {
	for _, base := range []string{filepath.Dir(document), "."} {
		if _, err := os.Stat(filepath.Join(base, token)); err == nil {
			return true
		}
	}
	return false
}

// TestInstructionDocsDoNotDescribeRemovedPlatforms pins the platform gate into
// prose: launchd and Darwin support was removed, so no instruction document may
// describe it.
func TestInstructionDocsDoNotDescribeRemovedPlatforms(t *testing.T) {
	removed := regexp.MustCompile(`(?i)launchd|RunAtLoad|KeepAlive|darwin`)
	if platform.IsSupported("darwin") {
		t.Skip("darwin is supported again; revisit the removed-platform list")
	}
	for _, file := range instructionDocs(t) {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		for _, match := range removed.FindAllStringIndex(string(content), -1) {
			line := 1 + strings.Count(string(content)[:match[0]], "\n")
			t.Errorf("%s:%d describes removed platform support (%q); supported platforms are %s",
				file, line, strings.TrimSpace(string(content)[match[0]:match[1]]), strings.Join(platform.SupportedGOOS(), ", "))
		}
	}
}

// TestElevationUsageCoversEveryCommand keeps --help's elevation section and the
// dispatcher from disagreeing: every top-level command must be classified, and
// the classification must come from cli.NeedsElevation.
func TestElevationUsageCoversEveryCommand(t *testing.T) {
	dispatched := dispatchedCommands(t)
	classified := map[string]bool{}
	for _, command := range cli.Commands {
		if len(command.Argv) > 0 {
			classified[command.Argv[0]] = true
		}
		for _, display := range []string{command.Display} {
			if !strings.Contains(cli.ElevationUsage(), display) {
				t.Errorf("cli.ElevationUsage() omits %q", display)
			}
		}
		if got, want := cli.NeedsElevation("linux", command.Argv), linuxElevationWanted(command.Display); got != want {
			t.Errorf("%s: linux elevation = %v, want %v", command.Display, got, want)
		}
	}
	// Aliases and commands kept only to print a replacement message carry no
	// elevation decision of their own.
	aliases := map[string]bool{"i": true, "ui": true, "ug": true, "v": true, "rules": true, "template": true}
	for _, command := range dispatched {
		if !classified[command] && !aliases[command] {
			t.Errorf("command %q has no elevation classification in usageCommands", command)
		}
	}
}

// linuxElevationWanted is the expected answer per command family. It lives in
// the test so a change to cli.NeedsElevation must be a deliberate edit here.
func linuxElevationWanted(display string) bool {
	switch {
	case strings.HasPrefix(display, "status"), strings.HasPrefix(display, "logs"),
		strings.HasPrefix(display, "versions"), strings.HasPrefix(display, "config preview"),
		strings.HasPrefix(display, "config adopt"), strings.HasPrefix(display, "subscription set"),
		strings.HasPrefix(display, "subscription update"):
		return false
	case display == "subscription schedule":
		return false
	case display == "(no arguments: TUI)":
		return true
	default:
		return true
	}
}

// dispatchedCommands reads the command literals out of the CLI dispatch table,
// so the test tracks the real dispatcher instead of a copy of it.
func dispatchedCommands(t *testing.T) []string {
	t.Helper()
	const path = "internal/cli/run.go"
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	seen := map[string]bool{}
	var mainFunc *ast.FuncDecl
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "Run" && fn.Recv != nil {
			mainFunc = fn
		}
	}
	if mainFunc == nil {
		t.Fatalf("%s has no Handler.Run method", path)
	}
	ast.Inspect(mainFunc, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.SwitchStmt:
			index, ok := typed.Tag.(*ast.IndexExpr)
			if !ok {
				return true
			}
			ident, ok := index.X.(*ast.Ident)
			if !ok || ident.Name != "args" {
				return true
			}
			if lit, ok := index.Index.(*ast.BasicLit); !ok || lit.Value != "0" {
				return true
			}
			for _, clause := range typed.Body.List {
				clauseBody, ok := clause.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range clauseBody.List {
					basic, ok := expr.(*ast.BasicLit)
					if !ok || basic.Kind != token.STRING {
						continue
					}
					seen[strings.Trim(basic.Value, `"`)] = true
				}
			}
		}
		return true
	})
	var commands []string
	for command := range seen {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	return commands
}

// TestDocumentedCommandsExist keeps every `mihomo-manager <command>` example in
// user-facing prose pointing at a command the dispatcher accepts.
func TestDocumentedCommandsExist(t *testing.T) {
	// Aliases and commands kept only to print a replacement message carry no
	// elevation decision of their own.
	aliases := map[string]bool{"i": true, "ui": true, "ug": true, "v": true, "rules": true, "template": true}
	known := map[string]bool{}
	for _, command := range dispatchedCommands(t) {
		known[command] = true
	}
	invocation := regexp.MustCompile("mihomo-manager ([a-z][a-z-]*)")
	for _, file := range append([]string{"README.md"}, instructionDocs(t)...) {
		content, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, match := range invocation.FindAllStringSubmatch(string(content), -1) {
			command := match[1]
			if known[command] || aliases[command] {
				continue
			}
			t.Errorf("%s documents 'mihomo-manager %s', which the dispatcher does not handle", file, command)
		}
	}
}

// TestReadmeLinksThisRepository stops a copied README from advertising another
// project's repository: at least one link must point at the module go.mod declares.
func TestReadmeLinksThisRepository(t *testing.T) {
	modulePath := modulePath(t)
	content, err := os.ReadFile("README.md")
	if err != nil {
		t.Skip("no README.md in this checkout")
	}
	if !strings.Contains(string(content), "https://"+modulePath) {
		t.Errorf("README.md links no https://%s URL; link this repository, not a copy", modulePath)
	}
}

func modulePath(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	fields := strings.Fields(string(content))
	for i, field := range fields {
		if field == "module" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	t.Fatal("go.mod has no module line")
	return ""
}

// TestInstructionCorpusStaysSmallAndUnique is the ratchet: the corpus may not
// grow past its budget, and no file may duplicate another one.
func TestInstructionCorpusStaysSmallAndUnique(t *testing.T) {
	docs := instructionDocs(t)
	total := 0
	byContent := map[string]string{}
	for _, file := range docs {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatalf("stat %s: %v", file, err)
		}
		total += int(info.Size())
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		key := strings.TrimSpace(string(content))
		if key == "" {
			continue
		}
		if first, seen := byContent[key]; seen {
			t.Errorf("%s duplicates %s; keep one copy", file, first)
			continue
		}
		byContent[key] = file
	}
	if total > instructionBudgetBytes {
		t.Errorf("instruction corpus is %d bytes, budget %d; enforce the rule in code and delete the prose",
			total, instructionBudgetBytes)
	}

	total = 0
	for _, file := range docFiles(t) {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatalf("stat %s: %v", file, err)
		}
		total += int(info.Size())
	}
	if total > docBudgetBytes {
		t.Errorf("doc/ is %d bytes, budget %d; a plan that outlives its work belongs in git history",
			total, docBudgetBytes)
	}
}

// TestSkillsDeclareFrontmatter fails a skill the harness cannot advertise: a
// skill whose frontmatter is missing never enters the catalog and is dead text.
func TestSkillsDeclareFrontmatter(t *testing.T) {
	root := ".agents/skills"
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Skip("no shared skills in this checkout")
	}
	names := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() {
			names[entry.Name()] = true
		}
	}
	for skill := range names {
		path := filepath.Join(root, skill, "SKILL.md")
		content, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s has no SKILL.md", skill)
			continue
		}
		text := string(content)
		if !strings.HasPrefix(text, "---\n") {
			t.Errorf("%s: SKILL.md must open with YAML frontmatter", skill)
			continue
		}
		end := strings.Index(text[4:], "\n---")
		if end < 0 {
			t.Errorf("%s: SKILL.md frontmatter is not closed", skill)
			continue
		}
		frontmatter := text[4 : 4+end]
		if !strings.Contains(frontmatter, "name: "+skill+"\n") {
			t.Errorf("%s: frontmatter name must match the directory", skill)
		}
		if !regexp.MustCompile(`(?m)^description: \S`).MatchString(frontmatter) {
			t.Errorf("%s: frontmatter needs a description", skill)
		}
	}
}
