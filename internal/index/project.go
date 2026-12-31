package index

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"

	"repokin/internal/graph"
	"repokin/internal/scan"
)

var (
	tsPath = regexp.MustCompile(`"([^"*\n]*)\*"\s*:\s*\[\s*"([^"*\n]*)\*"`)
	tsBase = regexp.MustCompile(`"baseUrl"\s*:\s*"([^"]*)"`)
)

// defaultRoots returns the usual folders for "@/" that hold any file.
func defaultRoots(files []scan.File) []string {
	var out []string
	for _, d := range [...]string{"resources/js", "src"} {
		for _, f := range files {
			if strings.HasPrefix(f.Path, d+"/") {
				out = append(out, d)
				break
			}
		}
	}
	return out
}

// environment reads the import names that the project files define: prefixes from
// tsconfig.json or jsconfig.json, module paths from go.mod, crate names from
// Cargo.toml and the names of workspace packages. Without any prefix "@/" stands
// for the usual folders.
func environment(t *scan.Tree, project []scan.File, roots []string) graph.Env {
	var env graph.Env
	for _, f := range project {
		src, err := t.Read(f.Path)
		if err != nil || src == "" {
			continue
		}
		dir := path.Dir(f.Path)
		switch path.Base(f.Path) {
		case "go.mod":
			if n := graph.GoModule(src); n != "" {
				env.Modules = append(env.Modules, graph.Module{Name: n, Dir: dir})
			}
		case "Cargo.toml":
			if n := graph.CrateName(src); n != "" {
				env.Crates = append(env.Crates, graph.Module{Name: n, Dir: dir})
			}
		case "package.json":
			var p struct{ Name string }
			if dir != "." && json.Unmarshal([]byte(src), &p) == nil && p.Name != "" {
				env.Packages = append(env.Packages, graph.Module{Name: p.Name, Dir: dir})
			}
		default:
			base := "."
			if m := tsBase.FindStringSubmatch(src); m != nil {
				base = m[1]
			}
			for _, m := range tsPath.FindAllStringSubmatch(src, -1) {
				if m[1] != "" {
					env.Aliases = append(env.Aliases, graph.Alias{Scope: dir, Prefix: m[1], Dir: path.Join(dir, base, m[2])})
				}
			}
		}
	}
	sort.SliceStable(env.Aliases, func(i, j int) bool { return len(env.Aliases[i].Scope) > len(env.Aliases[j].Scope) }) // the nearest file wins
	if len(env.Aliases) == 0 {
		for _, d := range roots {
			env.Aliases = append(env.Aliases, graph.Alias{Scope: ".", Prefix: "@/", Dir: d})
		}
	}
	return env
}
