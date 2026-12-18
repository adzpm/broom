//go:build ignore

// Command release-check refuses a release that would be built with a
// build tag: the demo build (-tags demo, docs/DEVELOPMENT.md) is for
// recordings only, and a release has no tag at all. It reads the
// configuration rather than searching its text, so a comment counts
// for nothing and every way YAML has of writing a key counts:
//
//   - GOFLAGS, as `go env GOFLAGS` would report it: from the
//     environment the release runs in, or else from the file `go env -w`
//     writes (read, not run: outside internal/safedelete broom runs no
//     command it has not declared);
//   - GoReleaser's configuration: a `tags` list, `-tags` among the
//     `flags`, or GOFLAGS with `-tags` in an `env`, of any build or of
//     its overrides, and GOFLAGS in the top-level `env`;
//   - the release workflow: GOFLAGS with `-tags` in any `env`, of the
//     workflow, a job or a step (the GoReleaser step's included).
//
// The release workflow runs it before anything is published:
//
//	go run scripts/release-check.go [.goreleaser.yaml [release.yml]]
//
// It is a file of its own (build tag ignore), so that the packages of
// broom do not depend on a YAML parser.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

func main() {
	goreleaser, workflow := ".goreleaser.yaml", ".github/workflows/release.yml"
	if len(os.Args) > 1 {
		goreleaser = os.Args[1]
	}

	if len(os.Args) > 2 {
		workflow = os.Args[2]
	}

	var problems []string

	if flags := goflags(); hasTags(flags) {
		problems = append(problems, "GOFLAGS of this environment names -tags: "+flags)
	}

	problems = append(problems, checkGoReleaser(goreleaser)...)
	problems = append(problems, checkWorkflow(workflow)...)

	for _, p := range problems {
		fmt.Println("::error::" + p + " (a release has no build tag; the demo build is for recordings only)")
	}

	if len(problems) > 0 {
		os.Exit(1)
	}

	fmt.Println("no build tag: not in GOFLAGS, " + goreleaser + " or " + workflow)
}

func hasTags(s string) bool { return strings.Contains(s, "-tags") }

// goflags is GOFLAGS as the go command takes it: the environment's,
// or else the one `go env -w` wrote to its file ($GOENV, or go/env in
// the user's configuration folder).
func goflags() string {
	if v, ok := os.LookupEnv("GOFLAGS"); ok {
		return v
	}

	file := os.Getenv("GOENV")
	if file == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return ""
		}

		file = filepath.Join(dir, "go", "env")
	}

	if file == "off" {
		return ""
	}

	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}

	for line := range strings.Lines(string(data)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "GOFLAGS="); ok {
			return v
		}
	}

	return ""
}

func read(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}

	return doc, nil
}

// checkGoReleaser looks at every build of the configuration and at the
// overrides of each.
func checkGoReleaser(path string) []string {
	doc, err := read(path)
	if err != nil {
		return []string{path + ": " + err.Error()}
	}

	problems := envGOFLAGS(path+": env", doc["env"])

	builds, _ := doc["builds"].([]any)
	for i, b := range builds {
		build, _ := b.(map[string]any)
		where := fmt.Sprintf("%s: builds[%d]", path, i)
		problems = append(problems, buildTags(where, build)...)

		overrides, _ := build["overrides"].([]any)
		for j, o := range overrides {
			override, _ := o.(map[string]any)
			problems = append(problems, buildTags(fmt.Sprintf("%s.overrides[%d]", where, j), override)...)
		}
	}

	return problems
}

func buildTags(where string, build map[string]any) []string {
	var problems []string

	if tags, ok := build["tags"]; ok && tags != nil {
		problems = append(problems, fmt.Sprintf("%s has tags: %v", where, tags))
	}

	flags, _ := build["flags"].([]any)
	for _, f := range flags {
		if s, ok := f.(string); ok && hasTags(s) {
			problems = append(problems, fmt.Sprintf("%s has the flag %q", where, s))
		}
	}

	return append(problems, envGOFLAGS(where+".env", build["env"])...)
}

// envGOFLAGS reads an env of GoReleaser, a list of KEY=value.
func envGOFLAGS(where string, env any) []string {
	var problems []string

	list, _ := env.([]any)
	for _, e := range list {
		if s, ok := e.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "GOFLAGS=") && hasTags(s) {
			problems = append(problems, fmt.Sprintf("%s sets %q", where, s))
		}
	}

	return problems
}

// checkWorkflow looks at every env of the workflow: its own, each job's
// and each step's, a mapping of KEY: value.
func checkWorkflow(path string) []string {
	doc, err := read(path)
	if err != nil {
		return []string{path + ": " + err.Error()}
	}

	problems := workflowEnv(path+": env", doc["env"])

	jobs, _ := doc["jobs"].(map[string]any)
	for name, j := range jobs {
		job, _ := j.(map[string]any)
		where := path + ": jobs." + name
		problems = append(problems, workflowEnv(where+".env", job["env"])...)

		steps, _ := job["steps"].([]any)
		for i, s := range steps {
			step, _ := s.(map[string]any)
			problems = append(problems, workflowEnv(fmt.Sprintf("%s.steps[%d].env", where, i), step["env"])...)
		}
	}

	return problems
}

func workflowEnv(where string, env any) []string {
	m, _ := env.(map[string]any)
	if v, ok := m["GOFLAGS"]; ok && hasTags(fmt.Sprint(v)) {
		return []string{fmt.Sprintf("%s sets GOFLAGS: %v", where, v)}
	}

	return nil
}
