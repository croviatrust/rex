package detect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Verb represents a standard project action.
type Verb string

const (
	VerbTest  Verb = "test"
	VerbRun   Verb = "run"
	VerbBuild Verb = "build"
	VerbDeps  Verb = "deps"
	VerbClean Verb = "clean"
	VerbFmt   Verb = "fmt"
	VerbLint  Verb = "lint"
)

// Detection holds the result of analyzing a project root.
type Detection struct {
	Stack      string          // e.g. "go", "node", "python", "rust"
	PkgMgr     string          // e.g. "pnpm", "npm", "yarn", "bun", "pip", "uv", "cargo"
	Commands   map[Verb]string // resolved commands per verb
	Frameworks []string
}

// Detect analyzes the project at root and returns the best detection.
func Detect(root string) Detection {
	d := Detection{Commands: make(map[Verb]string)}

	// Priority 1: task runners (Justfile, Makefile) — override language defaults
	if resolved := detectTaskRunner(root); resolved != nil {
		mergeCommands(d.Commands, resolved)
	}

	switch {
	case exists(root, "go.mod"):
		d.Stack = "go"
		d.PkgMgr = "go"
		setIfMissing(d.Commands, VerbTest, "go test ./...")
		setIfMissing(d.Commands, VerbBuild, "go build ./...")
		setIfMissing(d.Commands, VerbRun, detectGoRun(root))
		setIfMissing(d.Commands, VerbDeps, "go mod download")
		setIfMissing(d.Commands, VerbFmt, "gofmt -w .")
		setIfMissing(d.Commands, VerbLint, "go vet ./...")
		setIfMissing(d.Commands, VerbClean, "go clean -cache")

	case exists(root, "package.json"):
		d.Stack = "node"
		d.PkgMgr = detectNodePkgMgr(root)
		// A verb exists only when package.json has that script. `bun test`
		// is Bun's own runner, so a script named test is `bun run test`.
		scripts := nodeScripts(root)
		if _, ok := scripts["test"]; ok {
			setIfMissing(d.Commands, VerbTest, nodeCmd(d.PkgMgr, "test"))
		}
		switch {
		case hasScript(scripts, "dev"):
			setIfMissing(d.Commands, VerbRun, nodeCmd(d.PkgMgr, "dev"))
		case hasScript(scripts, "start"):
			setIfMissing(d.Commands, VerbRun, nodeCmd(d.PkgMgr, "start"))
		}
		if hasScript(scripts, "build") {
			setIfMissing(d.Commands, VerbBuild, nodeCmd(d.PkgMgr, "build"))
		}
		switch {
		case hasScript(scripts, "format"):
			setIfMissing(d.Commands, VerbFmt, nodeCmd(d.PkgMgr, "format"))
		case hasScript(scripts, "fmt"):
			setIfMissing(d.Commands, VerbFmt, nodeCmd(d.PkgMgr, "fmt"))
		}
		if hasScript(scripts, "lint") {
			setIfMissing(d.Commands, VerbLint, nodeCmd(d.PkgMgr, "lint"))
		}
		setIfMissing(d.Commands, VerbDeps, d.PkgMgr+" install")
		setIfMissing(d.Commands, VerbClean, "rm -rf node_modules dist .next .nuxt build out")

	case exists(root, "pyproject.toml"), exists(root, "requirements.txt"), exists(root, "setup.py"):
		d.Stack = "python"
		d.PkgMgr = detectPythonPkgMgr(root)
		setIfMissing(d.Commands, VerbTest, "pytest")
		setIfMissing(d.Commands, VerbRun, "python -m "+filepath.Base(root))
		setIfMissing(d.Commands, VerbBuild, "python -m build")
		setIfMissing(d.Commands, VerbDeps, pythonDepsCmd(d.PkgMgr))
		setIfMissing(d.Commands, VerbFmt, "black . || ruff format .")
		setIfMissing(d.Commands, VerbLint, "ruff check . || pylint .")
		setIfMissing(d.Commands, VerbClean, "rm -rf __pycache__ .pytest_cache dist build *.egg-info .venv")

	case exists(root, "Cargo.toml"):
		d.Stack = "rust"
		d.PkgMgr = "cargo"
		setIfMissing(d.Commands, VerbTest, "cargo test")
		setIfMissing(d.Commands, VerbRun, "cargo run")
		setIfMissing(d.Commands, VerbBuild, "cargo build")
		setIfMissing(d.Commands, VerbDeps, "cargo fetch")
		setIfMissing(d.Commands, VerbFmt, "cargo fmt")
		setIfMissing(d.Commands, VerbLint, "cargo clippy")
		setIfMissing(d.Commands, VerbClean, "cargo clean")

	case exists(root, "composer.json"):
		d.Stack = "php"
		d.PkgMgr = "composer"
		if exists(root, "artisan") {
			d.Frameworks = append(d.Frameworks, "laravel")
			setIfMissing(d.Commands, VerbTest, "php artisan test")
			setIfMissing(d.Commands, VerbRun, "php artisan serve")
			setIfMissing(d.Commands, VerbBuild, "php artisan optimize")
		} else {
			setIfMissing(d.Commands, VerbTest, "./vendor/bin/phpunit")
			setIfMissing(d.Commands, VerbRun, "php -S localhost:8000")
			setIfMissing(d.Commands, VerbBuild, "composer dump-autoload --optimize")
		}
		setIfMissing(d.Commands, VerbDeps, "composer install")
		setIfMissing(d.Commands, VerbFmt, "./vendor/bin/pint || ./vendor/bin/php-cs-fixer fix .")
		setIfMissing(d.Commands, VerbLint, "./vendor/bin/phpstan analyse")
		setIfMissing(d.Commands, VerbClean, "php artisan cache:clear 2>/dev/null; rm -rf vendor")

	case exists(root, "build.zig"):
		d.Stack = "zig"
		d.PkgMgr = "zig"
		setIfMissing(d.Commands, VerbTest, "zig build test")
		setIfMissing(d.Commands, VerbRun, "zig build run")
		setIfMissing(d.Commands, VerbBuild, "zig build")
		setIfMissing(d.Commands, VerbClean, "zig build --help 2>/dev/null; rm -rf zig-out zig-cache .zig-cache")

	case exists(root, "mix.exs"):
		d.Stack = "elixir"
		d.PkgMgr = "mix"
		if exists(root, "config") && exists(root, "lib") {
			if exists(root, "assets") {
				d.Frameworks = append(d.Frameworks, "phoenix")
				setIfMissing(d.Commands, VerbRun, "mix phx.server")
			}
		}
		setIfMissing(d.Commands, VerbTest, "mix test")
		setIfMissing(d.Commands, VerbRun, "iex -S mix")
		setIfMissing(d.Commands, VerbBuild, "mix compile")
		setIfMissing(d.Commands, VerbDeps, "mix deps.get")
		setIfMissing(d.Commands, VerbFmt, "mix format")
		setIfMissing(d.Commands, VerbLint, "mix credo")
		setIfMissing(d.Commands, VerbClean, "mix clean")

	case exists(root, "Gemfile"):
		d.Stack = "ruby"
		d.PkgMgr = "bundler"
		if exists(root, "config") && exists(root, "app") && exists(root, "Rakefile") {
			d.Frameworks = append(d.Frameworks, "rails")
			setIfMissing(d.Commands, VerbTest, "bundle exec rails test")
			setIfMissing(d.Commands, VerbRun, "bundle exec rails server")
			setIfMissing(d.Commands, VerbBuild, "bundle exec rails assets:precompile")
			setIfMissing(d.Commands, VerbClean, "bundle exec rails tmp:clear log:clear")
		} else {
			setIfMissing(d.Commands, VerbTest, "bundle exec rspec")
			setIfMissing(d.Commands, VerbRun, "bundle exec ruby main.rb")
			setIfMissing(d.Commands, VerbBuild, "bundle exec rake build")
			setIfMissing(d.Commands, VerbClean, "rm -rf tmp pkg")
		}
		setIfMissing(d.Commands, VerbDeps, "bundle install")
		setIfMissing(d.Commands, VerbFmt, "bundle exec rubocop -a")
		setIfMissing(d.Commands, VerbLint, "bundle exec rubocop")

	case exists(root, "pom.xml"):
		d.Stack = "java"
		d.PkgMgr = "maven"
		mvn := "mvn"
		if exists(root, "mvnw") || exists(root, "mvnw.cmd") {
			mvn = "./mvnw"
		}
		setIfMissing(d.Commands, VerbTest, mvn+" test")
		setIfMissing(d.Commands, VerbRun, mvn+" spring-boot:run")
		setIfMissing(d.Commands, VerbBuild, mvn+" package -DskipTests")
		setIfMissing(d.Commands, VerbDeps, mvn+" dependency:resolve")
		setIfMissing(d.Commands, VerbFmt, mvn+" spotless:apply")
		setIfMissing(d.Commands, VerbLint, mvn+" checkstyle:check")
		setIfMissing(d.Commands, VerbClean, mvn+" clean")

	case exists(root, "build.gradle"), exists(root, "build.gradle.kts"):
		d.Stack = "java"
		d.PkgMgr = "gradle"
		gradle := "gradle"
		if exists(root, "gradlew") || exists(root, "gradlew.bat") {
			gradle = "./gradlew"
		}
		setIfMissing(d.Commands, VerbTest, gradle+" test")
		setIfMissing(d.Commands, VerbRun, gradle+" bootRun")
		setIfMissing(d.Commands, VerbBuild, gradle+" build -x test")
		setIfMissing(d.Commands, VerbDeps, gradle+" dependencies")
		setIfMissing(d.Commands, VerbFmt, gradle+" spotlessApply")
		setIfMissing(d.Commands, VerbLint, gradle+" check")
		setIfMissing(d.Commands, VerbClean, gradle+" clean")

	case exists(root, "docker-compose.yml"), exists(root, "docker-compose.yaml"), exists(root, "compose.yml"), exists(root, "compose.yaml"):
		d.Stack = "docker"
		d.PkgMgr = "docker"
		setIfMissing(d.Commands, VerbRun, "docker compose up")
		setIfMissing(d.Commands, VerbBuild, "docker compose build")
		setIfMissing(d.Commands, VerbClean, "docker compose down")
	}

	// Priority 0 (applied last = wins): rex.toml explicit overrides
	if cfg := LoadConfig(root); cfg != nil {
		mergeCommands(d.Commands, cfg)
	}

	return d
}

func detectTaskRunner(root string) map[Verb]string {
	// Justfile
	if exists(root, "Justfile") || exists(root, "justfile") {
		return parseJustfile(root)
	}
	// Makefile
	if exists(root, "Makefile") || exists(root, "makefile") {
		return parseMakefile(root)
	}
	if exists(root, "Taskfile.yml") || exists(root, "Taskfile.yaml") || exists(root, "taskfile.yml") {
		return parseTaskfile(root)
	}
	return nil
}

func detectNodePkgMgr(root string) string {
	switch {
	case exists(root, "bun.lockb"), exists(root, "bun.lock"):
		return "bun"
	case exists(root, "pnpm-lock.yaml"):
		return "pnpm"
	case exists(root, "yarn.lock"):
		return "yarn"
	default:
		return "npm"
	}
}

func nodeScripts(root string) map[string]string {
	b, err := os.ReadFile(filepath.Join(root, "package.json"))
	if err != nil {
		return nil
	}
	var pkg struct {
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(b, &pkg) != nil {
		return nil
	}
	return pkg.Scripts
}

func hasScript(scripts map[string]string, name string) bool {
	_, ok := scripts[name]
	return ok
}

// nodeCmd names the package-manager invocation of a script. npm, pnpm and
// yarn accept `test` without `run`; Bun's bare `test` is a different tool.
func nodeCmd(mgr, script string) string {
	if script == "test" && mgr != "bun" {
		return mgr + " test"
	}
	return mgr + " run " + script
}

func detectPythonPkgMgr(root string) string {
	if exists(root, "uv.lock") {
		return "uv"
	}
	if exists(root, "poetry.lock") {
		return "poetry"
	}
	if exists(root, "Pipfile.lock") {
		return "pipenv"
	}
	return "pip"
}

func pythonDepsCmd(mgr string) string {
	switch mgr {
	case "uv":
		return "uv sync"
	case "poetry":
		return "poetry install"
	case "pipenv":
		return "pipenv install"
	default:
		return "pip install -r requirements.txt"
	}
}

func detectGoRun(root string) string {
	// Look for cmd/ directory with a main package
	cmd := filepath.Join(root, "cmd")
	entries, err := os.ReadDir(cmd)
	if err == nil && len(entries) > 0 {
		for _, e := range entries {
			if e.IsDir() {
				return "go run ./cmd/" + e.Name()
			}
		}
	}
	return "go run ."
}

func parseMakefile(root string) map[Verb]string {
	b, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		b, err = os.ReadFile(filepath.Join(root, "makefile"))
		if err != nil {
			return nil
		}
	}
	return targetsToCommands(string(b), "make ", false)
}

func parseTaskfile(root string) map[Verb]string {
	var b []byte
	var err error
	for _, name := range []string{"Taskfile.yml", "Taskfile.yaml", "taskfile.yml"} {
		b, err = os.ReadFile(filepath.Join(root, name))
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil
	}
	return targetsToCommands(string(b), "task ", true)
}

// recipeName returns the target before the first colon. Prerequisites
// (`test: deps`) count. Assignments (`FOO := bar`) and pattern rules do not.
func recipeName(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ".") {
		return ""
	}
	if strings.Contains(line, ":=") || strings.Contains(line, "?=") || strings.Contains(line, "!=") {
		return ""
	}
	i := strings.IndexByte(line, ':')
	if i <= 0 {
		return ""
	}
	name := strings.TrimSpace(line[:i])
	if name == "" || strings.ContainsAny(name, " \t$%") {
		return ""
	}
	return name
}

func targetsToCommands(text, prefix string, tasksSection bool) map[Verb]string {
	verbMap := map[string]Verb{
		"test": VerbTest, "run": VerbRun, "build": VerbBuild,
		"dev": VerbRun, "start": VerbRun, "serve": VerbRun,
		"install": VerbDeps, "deps": VerbDeps,
		"fmt": VerbFmt, "format": VerbFmt,
		"lint": VerbLint, "check": VerbLint,
		"clean": VerbClean,
	}
	cmds := make(map[Verb]string)
	inTasks := !tasksSection
	for _, line := range strings.Split(text, "\n") {
		if tasksSection {
			if strings.TrimSpace(line) == "tasks:" {
				inTasks = true
				continue
			}
			if !inTasks {
				continue
			}
			if len(line) > 0 && (line[0] != ' ' && line[0] != '\t') && strings.TrimSpace(line) != "" {
				break
			}
			if !strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "   ") {
				continue
			}
		}
		name := recipeName(line)
		if v, ok := verbMap[strings.ToLower(name)]; ok {
			cmds[v] = prefix + name
		}
	}
	return cmds
}

func parseJustfile(root string) map[Verb]string {
	path := filepath.Join(root, "Justfile")
	b, err := os.ReadFile(path)
	if err != nil {
		b, err = os.ReadFile(filepath.Join(root, "justfile"))
		if err != nil {
			return nil
		}
	}
	var kept []string
	for _, line := range strings.Split(string(b), "\n") {
		if len(line) == 0 || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		kept = append(kept, line)
	}
	return targetsToCommands(strings.Join(kept, "\n"), "just ", false)
}

func mergeCommands(dst, src map[Verb]string) {
	for k, v := range src {
		dst[k] = v
	}
}

func setIfMissing(m map[Verb]string, k Verb, v string) {
	if _, ok := m[k]; !ok && v != "" {
		m[k] = v
	}
}

func exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}
