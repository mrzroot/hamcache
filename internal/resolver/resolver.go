package resolver

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type Dependency struct {
	Ecosystem string `json:"ecosystem"` // "npm" or "pypi"
	Name      string `json:"name"`
	Version   string `json:"version"`
	URL       string `json:"url,omitempty"`
	Integrity string `json:"integrity,omitempty"`
}

// ResolveFile parses a lockfile or requirements file by filename or content format.
func ResolveFile(filePath string) ([]Dependency, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	base := strings.ToLower(filepath.Base(filePath))
	switch {
	case base == "package-lock.json":
		return ParsePackageLockJSON(data)
	case base == "pnpm-lock.yaml":
		return ParsePnpmLockYAML(data)
	case base == "yarn.lock":
		return ParseYarnLock(data)
	case base == "poetry.lock":
		return ParsePoetryLock(data)
	case base == "uv.lock":
		return ParseUvLock(data)
	case strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"):
		return ParseRequirementsTxt(data)
	default:
		return nil, fmt.Errorf("unsupported lockfile format: %s", base)
	}
}

// ResolveProject scans a directory for known lockfiles and merges resolved dependencies.
func ResolveProject(projectDir string) ([]Dependency, []string, error) {
	candidates := []string{
		"package-lock.json",
		"pnpm-lock.yaml",
		"yarn.lock",
		"requirements.txt",
		"poetry.lock",
		"uv.lock",
	}
	var all []Dependency
	var matched []string
	seen := make(map[string]bool)

	for _, name := range candidates {
		p := filepath.Join(projectDir, name)
		if _, err := os.Stat(p); err != nil {
			continue
		}
		deps, err := ResolveFile(p)
		if err != nil {
			return nil, nil, fmt.Errorf("parse %s: %w", name, err)
		}
		matched = append(matched, name)
		for _, d := range deps {
			k := d.Ecosystem + ":" + d.Name + "@" + d.Version
			if !seen[k] {
				seen[k] = true
				all = append(all, d)
			}
		}
	}
	return all, matched, nil
}

func ParsePackageLockJSON(data []byte) ([]Dependency, error) {
	var raw struct {
		Packages map[string]struct {
			Version   string `json:"version"`
			Resolved  string `json:"resolved"`
			Integrity string `json:"integrity"`
		} `json:"packages"`
		Dependencies map[string]struct {
			Version   string `json:"version"`
			Resolved  string `json:"resolved"`
			Integrity string `json:"integrity"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	var out []Dependency
	seen := make(map[string]bool)

	for k, pkg := range raw.Packages {
		if k == "" || pkg.Version == "" {
			continue
		}
		name := strings.TrimPrefix(k, "node_modules/")
		if idx := strings.LastIndex(name, "node_modules/"); idx >= 0 {
			name = name[idx+len("node_modules/"):]
		}
		id := name + "@" + pkg.Version
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Dependency{
			Ecosystem: "npm",
			Name:      name,
			Version:   pkg.Version,
			URL:       pkg.Resolved,
			Integrity: pkg.Integrity,
		})
	}
	for name, dep := range raw.Dependencies {
		if dep.Version == "" {
			continue
		}
		id := name + "@" + dep.Version
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, Dependency{
			Ecosystem: "npm",
			Name:      name,
			Version:   dep.Version,
			URL:       dep.Resolved,
			Integrity: dep.Integrity,
		})
	}
	return out, nil
}

func ParsePnpmLockYAML(data []byte) ([]Dependency, error) {
	var doc struct {
		Packages map[string]struct {
			Resolution struct {
				Tarball   string `yaml:"tarball"`
				Integrity string `yaml:"integrity"`
			} `yaml:"resolution"`
		} `yaml:"packages"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	var out []Dependency
	for key, meta := range doc.Packages {
		clean := strings.TrimPrefix(key, "/")
		if idx := strings.Index(clean, "("); idx > 0 {
			clean = clean[:idx]
		}
		at := strings.LastIndex(clean, "@")
		if at <= 0 {
			continue
		}
		name := clean[:at]
		ver := clean[at+1:]
		out = append(out, Dependency{
			Ecosystem: "npm",
			Name:      name,
			Version:   ver,
			URL:       meta.Resolution.Tarball,
			Integrity: meta.Resolution.Integrity,
		})
	}
	return out, nil
}

func ParseYarnLock(data []byte) ([]Dependency, error) {
	var out []Dependency
	var curName, curVer, curResolved, curIntegrity string
	flush := func() {
		if curName != "" && curVer != "" {
			out = append(out, Dependency{
				Ecosystem: "npm",
				Name:      curName,
				Version:   curVer,
				URL:       curResolved,
				Integrity: curIntegrity,
			})
		}
		curName, curVer, curResolved, curIntegrity = "", "", "", ""
	}

	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := sc.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") && strings.HasSuffix(trimmed, ":") {
			flush()
			header := strings.TrimSuffix(trimmed, ":")
			first := strings.Split(header, ",")[0]
			first = strings.Trim(strings.TrimSpace(first), `"`)
			if at := strings.LastIndex(first, "@"); at > 0 {
				curName = first[:at]
			}
			continue
		}
		if strings.HasPrefix(trimmed, "version ") {
			curVer = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "version ")), `"`)
			curVer = strings.TrimPrefix(curVer, ": ")
		} else if strings.HasPrefix(trimmed, "version:") {
			curVer = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "version:")), `"`)
		} else if strings.HasPrefix(trimmed, "resolved ") {
			curResolved = strings.Trim(strings.TrimSpace(strings.TrimPrefix(trimmed, "resolved ")), `"`)
		} else if strings.HasPrefix(trimmed, "integrity ") {
			curIntegrity = strings.TrimSpace(strings.TrimPrefix(trimmed, "integrity "))
		}
	}
	flush()
	return out, sc.Err()
}

var reqLineRe = regexp.MustCompile(`^([A-Za-z0-9_.\-]+)\s*(?:==|>=|<=|~=|!=|>|<)?\s*([A-Za-z0-9_.\-+!]*)`)

func ParseRequirementsTxt(data []byte) ([]Dependency, error) {
	var out []Dependency
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if idx := strings.Index(line, ";"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if idx := strings.Index(line, "#"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if idx := strings.Index(line, "["); idx >= 0 {
			if end := strings.Index(line, "]"); end > idx {
				line = line[:idx] + line[end+1:]
			}
		}
		m := reqLineRe.FindStringSubmatch(line)
		if len(m) >= 2 {
			ver := "latest"
			if len(m) >= 3 && m[2] != "" {
				ver = m[2]
			}
			out = append(out, Dependency{
				Ecosystem: "pypi",
				Name:      strings.ToLower(m[1]),
				Version:   ver,
			})
		}
	}
	return out, sc.Err()
}

func ParsePoetryLock(data []byte) ([]Dependency, error) {
	return parseTomlPackages(string(data), "[[package]]")
}

func ParseUvLock(data []byte) ([]Dependency, error) {
	return parseTomlPackages(string(data), "[[package]]")
}

func parseTomlPackages(content, sectionHeader string) ([]Dependency, error) {
	var out []Dependency
	var inPkg bool
	var name, ver string

	flush := func() {
		if inPkg && name != "" && ver != "" {
			out = append(out, Dependency{
				Ecosystem: "pypi",
				Name:      strings.ToLower(name),
				Version:   ver,
			})
		}
		name, ver = "", ""
	}

	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == sectionHeader {
			flush()
			inPkg = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			flush()
			inPkg = false
			continue
		}
		if !inPkg {
			continue
		}
		if strings.HasPrefix(line, "name") {
			if parts := strings.SplitN(line, "=", 2); len(parts) == 2 && strings.TrimSpace(parts[0]) == "name" {
				name = strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			}
		} else if strings.HasPrefix(line, "version") {
			if parts := strings.SplitN(line, "=", 2); len(parts) == 2 && strings.TrimSpace(parts[0]) == "version" {
				ver = strings.Trim(strings.TrimSpace(parts[1]), `"'`)
			}
		}
	}
	flush()
	return out, sc.Err()
}
