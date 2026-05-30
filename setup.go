package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ---- entry point ----

func main() {
	linux := flag.Bool("linux", false, "run linux setup")
	windows := flag.Bool("windows", false, "run windows setup")
	wsl := flag.Bool("wsl", false, "run wsl setup")
	flag.Parse()

	selected := 0
	for _, f := range []bool{*linux, *windows, *wsl} {
		if f {
			selected++
		}
	}
	if selected != 1 {
		fmt.Fprintln(os.Stderr, "ERROR: specify exactly one of --linux, --windows, or --wsl")
		os.Exit(1)
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: cannot determine executable path: %v\n", err)
		os.Exit(1)
	}
	setupDir := filepath.Dir(exe)

	var platform string
	switch {
	case *linux:
		platform = "linux"
	case *windows:
		platform = "windows"
	case *wsl:
		platform = "wsl"
	}

	packagesDir := filepath.Join(setupDir, "..", "packages")
	mappingsPath := filepath.Join(setupDir, platform, "mappings.yaml")

	data, err := os.ReadFile(mappingsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: cannot read %s: %v\n", mappingsPath, err)
		os.Exit(1)
	}

	mappings, err := parseMappings(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: cannot parse mappings.yaml: %v\n", err)
		os.Exit(1)
	}

	runMappings(packagesDir, mappings)
}

// ---- yaml ----

func parseMappings(data []byte) (map[string]any, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind == 0 {
		return map[string]any{}, nil
	}
	result, ok := nodeToMap(doc.Content[0])
	if !ok {
		return nil, fmt.Errorf("expected top-level mapping")
	}
	return result, nil
}

func nodeToMap(n *yaml.Node) (map[string]any, bool) {
	if n.Kind != yaml.MappingNode {
		return nil, false
	}
	out := make(map[string]any)
	for i := 0; i+1 < len(n.Content); i += 2 {
		key := n.Content[i].Value
		val := n.Content[i+1]
		switch val.Kind {
		case yaml.MappingNode:
			nested, _ := nodeToMap(val)
			out[key] = nested
		case yaml.ScalarNode:
			out[key] = val.Value
		case yaml.SequenceNode:
			var targets []string
			for _, item := range val.Content {
				targets = append(targets, item.Value)
			}
			out[key] = targets
		}
	}
	return out, true
}

// ---- native symlinks (linux / windows) ----

func expandPath(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

func createSymlink(source, target string) {
	if _, err := os.Stat(source); os.IsNotExist(err) {
		fmt.Printf("WARN  skipping (source not found): %s\n", source)
		return
	}

	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR mkdir %s: %v\n", filepath.Dir(target), err)
		return
	}

	info, err := os.Lstat(target)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			os.Remove(target)
		} else {
			fmt.Printf("Target exists and is not a symlink: %s\n", target)
			fmt.Print("Overwrite? [y/N] ")
			var response string
			fmt.Scanln(&response)
			if strings.ToLower(strings.TrimSpace(response)) != "y" {
				fmt.Printf("Skipped: %s\n", target)
				return
			}
			if err := os.RemoveAll(target); err != nil {
				fmt.Fprintf(os.Stderr, "ERROR removing %s: %v\n", target, err)
				return
			}
		}
	}

	if err := os.Symlink(source, target); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR %s -> %s: %v\n", target, source, err)
		return
	}
	fmt.Printf("Linked: %s -> %s\n", target, source)
}

func runMappings(packagesDir string, mappings map[string]any) {
	home, _ := os.UserHomeDir()

	for pkg, value := range mappings {
		pkgDir := filepath.Join(packagesDir, pkg)

		switch v := value.(type) {
		case string:
			var target string
			if v == "" {
				target = filepath.Join(home, ".config", pkg)
			} else {
				target = expandPath(v)
			}
			createSymlink(pkgDir, target)

		case map[string]any:
			for name, rawTarget := range v {
				source := filepath.Join(pkgDir, name)
				switch t := rawTarget.(type) {
				case string:
					createSymlink(source, expandPath(t))
				case []string:
					for _, target := range t {
						createSymlink(source, expandPath(target))
					}
				default:
					fmt.Printf("WARN  skipping (invalid target): %s/%s\n", pkg, name)
				}
			}

		case nil:
			createSymlink(pkgDir, filepath.Join(home, ".config", pkg))

		default:
			fmt.Printf("WARN  unexpected type for package %q\n", pkg)
		}
	}
}

