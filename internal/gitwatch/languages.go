package gitwatch

import (
	"cmp"
	"maps"
	"path"
	"slices"
	"strings"
)

var byExtension = map[string]string{
	".go": "Go", ".ts": "TypeScript", ".tsx": "TypeScript", ".js": "JavaScript", ".jsx": "JavaScript", ".mjs": "JavaScript", ".py": "Python", ".rs": "Rust",
	".java": "Java", ".kt": "Kotlin", ".kts": "Kotlin", ".c": "C", ".cpp": "C++", ".cc": "C++", ".cxx": "C++", ".hpp": "C++", ".cs": "C#", ".rb": "Ruby", ".php": "PHP",
	".swift": "Swift", ".dart": "Dart", ".sql": "SQL", ".sh": "Shell", ".bash": "Shell", ".fish": "Shell", ".html": "HTML", ".css": "CSS", ".scss": "CSS",
	".vue": "Vue", ".svelte": "Svelte", ".lua": "Lua", ".zig": "Zig", ".hs": "Haskell", ".ex": "Elixir", ".exs": "Elixir", ".scala": "Scala", ".r": "R", ".jl": "Julia",
	".tf": "Terraform", ".ipynb": "Jupyter", ".tex": "LaTeX", ".m": "MATLAB",
}

// languages names what a repository is written in, from the names of its
// files. Copied-in code and languages that are barely there are left out.
func languages(names string) []string {
	count := map[string]int{}
	total := 0
	for name := range strings.SplitSeq(names, "\x00") {
		if strings.Contains(name, "node_modules/") || strings.Contains(name, "vendor/") || strings.Contains(name, "third_party/") || strings.HasSuffix(name, ".min.js") {
			continue
		}
		if l := byExtension[strings.ToLower(path.Ext(name))]; l != "" {
			count[l]++
			total++
		}
	}
	out := slices.SortedFunc(maps.Keys(count), func(a, b string) int { return cmp.Or(count[b]-count[a], cmp.Compare(a, b)) })
	out = slices.DeleteFunc(out, func(l string) bool { return count[l]*20 < total })
	return append([]string{}, out[:min(len(out), 6)]...)
}
