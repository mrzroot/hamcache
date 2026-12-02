package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mrzroot/hamcache/internal/api"
	"github.com/mrzroot/hamcache/internal/bundle"
	"github.com/mrzroot/hamcache/internal/gateway"
	"github.com/mrzroot/hamcache/internal/resolver"
	"github.com/mrzroot/hamcache/internal/storage"
)

func defaultDataDir() string {
	if v := os.Getenv("HAMCACHE_DATA_DIR"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".hamcache"
	}
	return filepath.Join(home, ".hamcache")
}

func main() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]
	var err error

	switch cmd {
	case "start":
		err = cmdStart(args)
	case "status":
		err = cmdStatus(args)
	case "stats":
		err = cmdStats(args)
	case "prefetch":
		err = cmdPrefetch(args)
	case "bundle":
		err = cmdBundle(args)
	case "cache":
		err = cmdCache(args)
	case "token":
		err = cmdToken(args)
	case "-h", "--help", "help":
		printUsage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		printUsage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`HAMCACHE — Local-First Package Infrastructure ("Download Once. Build Anywhere.")

Usage:
  hamcache start [--addr 127.0.0.1:4873] [--data ~/.hamcache] [--quota-mb 2048]
  hamcache status [--url http://127.0.0.1:4873]
  hamcache stats [--data ~/.hamcache] [--json]
  hamcache prefetch <lockfile-or-dir> [--data ~/.hamcache]
  hamcache bundle create <project-dir> [-o bundle.hcb] [--data ~/.hamcache]
  hamcache bundle verify <bundle.hcb>
  hamcache bundle restore <bundle.hcb> [--data ~/.hamcache]
  hamcache cache inspect [--ecosystem npm|pypi|docker] [--data ~/.hamcache]
  hamcache cache clean [--max-age 0s] [--data ~/.hamcache]
  hamcache token create <name> [--data ~/.hamcache]`)
}

func parseFlexFlags(fs *flag.FlagSet, args []string) error {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) {
				name := strings.TrimLeft(a, "-")
				if f := fs.Lookup(name); f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						i++
						flags = append(flags, args[i])
					}
				}
			}
		} else {
			pos = append(pos, a)
		}
	}
	return fs.Parse(append(flags, pos...))
}

func cmdStart(args []string) error {
	fs := flag.NewFlagSet("start", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:4873", "listen address")
	dataDir := fs.String("data", defaultDataDir(), "storage directory")
	quotaMB := fs.Int64("quota-mb", 2048, "storage quota in MiB")
	requireAuth := fs.Bool("auth", false, "require bearer/basic token even on localhost")
	allowLoopback := fs.Bool("allow-loopback-upstream", false, "allow loopback upstreams (testing only)")
	npmUp := fs.String("npm-upstream", "https://registry.npmjs.org", "npm upstream URL")
	pypiUp := fs.String("pypi-upstream", "https://pypi.org", "PyPI upstream URL")
	dockerUp := fs.String("docker-upstream", "https://registry-1.docker.io", "Docker V2 upstream URL")
	webDist := fs.String("web-dist", "web/dist", "path to built dashboard static files")
	_ = parseFlexFlags(fs, args)

	store, err := storage.NewStore(*dataDir, (*quotaMB)*1024*1024)
	if err != nil {
		return err
	}
	defer store.Close()

	cfg := gateway.DefaultConfig()
	cfg.ListenAddr = *addr
	cfg.RequireAuth = *requireAuth
	cfg.AllowLoopbackUpstream = *allowLoopback
	cfg.NPMUpstream = *npmUp
	cfg.PyPIUpstream = *pypiUp
	cfg.DockerUpstream = *dockerUp

	gw, err := gateway.New(cfg, store)
	if err != nil {
		return err
	}

	resolvedWeb := *webDist
	if _, err := os.Stat(resolvedWeb); err != nil {
		resolvedWeb = ""
	}
	srv := api.NewServer(store, gw, resolvedWeb)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("HAMCACHE listening on http://%s (data=%s, auth=%v)\n", cfg.ListenAddr, *dataDir, gw.Config().RequireAuth)
		fmt.Printf("  npm registry : http://%s/npm/\n", cfg.ListenAddr)
		fmt.Printf("  pypi index   : http://%s/pypi/simple/\n", cfg.ListenAddr)
		fmt.Printf("  docker v2    : http://%s/v2/\n", cfg.ListenAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sigCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(ctx)
	case err := <-errCh:
		return err
	}
}

func cmdStatus(args []string) error {
	fs := flag.NewFlagSet("status", flag.ExitOnError)
	baseURL := fs.String("url", "http://127.0.0.1:4873", "daemon base URL")
	_ = parseFlexFlags(fs, args)

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(strings.TrimRight(*baseURL, "/") + "/api/health")
	if err != nil {
		return fmt.Errorf("daemon unreachable at %s: %w", *baseURL, err)
	}
	defer resp.Body.Close()

	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return err
	}
	out, _ := json.MarshalIndent(payload, "", "  ")
	fmt.Println(string(out))
	return nil
}

func cmdStats(args []string) error {
	fs := flag.NewFlagSet("stats", flag.ExitOnError)
	dataDir := fs.String("data", defaultDataDir(), "storage directory")
	asJSON := fs.Bool("json", false, "output JSON")
	_ = parseFlexFlags(fs, args)

	store, err := storage.NewStore(*dataDir, 2048*1024*1024)
	if err != nil {
		return err
	}
	defer store.Close()

	st, err := store.GetStats()
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(st, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Printf("Artifacts : %d\n", st.TotalArtifacts)
	fmt.Printf("Stored    : %d bytes (quota %d bytes)\n", st.TotalBytes, st.QuotaBytes)
	fmt.Printf("Requests  : %d (hits=%d, misses=%d, failed=%d)\n", st.TotalRequests, st.CacheHits, st.CacheMisses, st.FailedRequests)
	fmt.Printf("Hit Ratio : %.1f%%\n", st.HitRatio*100)
	fmt.Printf("Saved     : %d bytes\n", st.BytesSaved)
	return nil
}

func cmdPrefetch(args []string) error {
	fs := flag.NewFlagSet("prefetch", flag.ExitOnError)
	dataDir := fs.String("data", defaultDataDir(), "storage directory")
	npmUp := fs.String("npm-upstream", "https://registry.npmjs.org", "npm upstream URL")
	allowLoopback := fs.Bool("allow-loopback-upstream", false, "allow loopback upstreams")
	_ = parseFlexFlags(fs, args)
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: hamcache prefetch <lockfile-or-dir>")
	}
	target := fs.Arg(0)

	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	var deps []resolver.Dependency
	if info.IsDir() {
		deps, _, err = resolver.ResolveProject(target)
	} else {
		deps, err = resolver.ResolveFile(target)
	}
	if err != nil {
		return err
	}

	store, err := storage.NewStore(*dataDir, 2048*1024*1024)
	if err != nil {
		return err
	}
	defer store.Close()

	cfg := gateway.DefaultConfig()
	cfg.AllowLoopbackUpstream = *allowLoopback
	cfg.NPMUpstream = *npmUp
	gw, err := gateway.New(cfg, store)
	if err != nil {
		return err
	}

	fmt.Printf("Resolved %d dependencies from %s\n", len(deps), target)
	fetched := 0
	for _, d := range deps {
		if d.URL == "" {
			continue
		}
		key := fmt.Sprintf("%s:%s@%s", d.Ecosystem, d.Name, d.Version)
		if _, err := gw.PrefetchURL(context.Background(), key, d.Ecosystem, d.Name, d.Version, d.URL); err != nil {
			fmt.Fprintf(os.Stderr, "  warn: prefetch %s failed: %v\n", key, err)
			continue
		}
		fetched++
	}
	fmt.Printf("Prefetched %d artifact(s) with resolved URLs\n", fetched)
	return nil
}

func cmdBundle(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hamcache bundle <create|verify|restore> ...")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "create":
		fs := flag.NewFlagSet("bundle create", flag.ExitOnError)
		dataDir := fs.String("data", defaultDataDir(), "storage directory")
		out := fs.String("o", "", "output .hcb file path")
		_ = parseFlexFlags(fs, rest)
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: hamcache bundle create <project-dir> [-o out.hcb]")
		}
		projDir := fs.Arg(0)
		outPath := *out
		if outPath == "" {
			outPath = filepath.Base(filepath.Clean(projDir)) + ".hcb"
		}
		store, err := storage.NewStore(*dataDir, 2048*1024*1024)
		if err != nil {
			return err
		}
		defer store.Close()

		var filter map[string]bool
		if deps, matched, err := resolver.ResolveProject(projDir); err == nil && len(matched) > 0 && len(deps) > 0 {
			arts, _ := store.ListArtifacts("", 1000)
			tmp := make(map[string]bool)
			for _, a := range arts {
				for _, d := range deps {
					if a.Ecosystem == d.Ecosystem && (a.Name == d.Name || strings.Contains(a.Key, d.Name)) {
						tmp[a.Key] = true
					}
				}
			}
			if len(tmp) > 0 {
				filter = tmp
			}
		}

		m, err := bundle.Create(store, outPath, filepath.Base(filepath.Clean(projDir)), filter)
		if err != nil {
			return err
		}
		fmt.Printf("Created bundle %s (%d entries)\n", outPath, len(m.Entries))
		return nil

	case "verify":
		if len(rest) < 1 {
			return fmt.Errorf("usage: hamcache bundle verify <file.hcb>")
		}
		m, err := bundle.Verify(rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("Verified %s: OK (%s, %d entries)\n", rest[0], m.ProjectName, len(m.Entries))
		return nil

	case "restore":
		fs := flag.NewFlagSet("bundle restore", flag.ExitOnError)
		dataDir := fs.String("data", defaultDataDir(), "storage directory")
		_ = parseFlexFlags(fs, rest)
		if fs.NArg() < 1 {
			return fmt.Errorf("usage: hamcache bundle restore <file.hcb> [--data dir]")
		}
		store, err := storage.NewStore(*dataDir, 2048*1024*1024)
		if err != nil {
			return err
		}
		defer store.Close()

		m, count, err := bundle.Restore(store, fs.Arg(0))
		if err != nil {
			return err
		}
		fmt.Printf("Restored %d artifact(s) from %s (%s)\n", count, fs.Arg(0), m.ProjectName)
		return nil

	default:
		return fmt.Errorf("unknown bundle subcommand: %s", sub)
	}
}

func cmdCache(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: hamcache cache <inspect|clean> ...")
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "inspect":
		fs := flag.NewFlagSet("cache inspect", flag.ExitOnError)
		dataDir := fs.String("data", defaultDataDir(), "storage directory")
		eco := fs.String("ecosystem", "", "filter by ecosystem")
		_ = parseFlexFlags(fs, rest)

		store, err := storage.NewStore(*dataDir, 2048*1024*1024)
		if err != nil {
			return err
		}
		defer store.Close()

		arts, err := store.ListArtifacts(*eco, 200)
		if err != nil {
			return err
		}
		fmt.Printf("%-10s %-36s %-10s %-6s %s\n", "ECOSYSTEM", "KEY", "SIZE", "HITS", "SHA256")
		for _, a := range arts {
			fmt.Printf("%-10s %-36s %-10d %-6d %s\n", a.Ecosystem, a.Key, a.SizeBytes, a.HitCount, a.SHA256[:12])
		}
		return nil

	case "clean":
		fs := flag.NewFlagSet("cache clean", flag.ExitOnError)
		dataDir := fs.String("data", defaultDataDir(), "storage directory")
		maxAge := fs.Duration("max-age", 0, "remove artifacts older than duration (0 = all)")
		_ = parseFlexFlags(fs, rest)

		store, err := storage.NewStore(*dataDir, 2048*1024*1024)
		if err != nil {
			return err
		}
		defer store.Close()

		removed, freed, err := store.Clean(*maxAge)
		if err != nil {
			return err
		}
		fmt.Printf("Cleaned %d artifact(s), freed %d bytes\n", removed, freed)
		return nil

	default:
		return fmt.Errorf("unknown cache subcommand: %s", sub)
	}
}

func cmdToken(args []string) error {
	if len(args) < 2 || args[0] != "create" {
		return fmt.Errorf("usage: hamcache token create <name> [--data dir]")
	}
	fs := flag.NewFlagSet("token create", flag.ExitOnError)
	dataDir := fs.String("data", defaultDataDir(), "storage directory")
	_ = parseFlexFlags(fs, args[2:])

	store, err := storage.NewStore(*dataDir, 2048*1024*1024)
	if err != nil {
		return err
	}
	defer store.Close()

	plain, rec, err := store.CreateToken(args[1])
	if err != nil {
		return err
	}
	fmt.Printf("Token created (%s): %s\nStore this securely; it will not be shown again.\n", rec.Name, plain)
	return nil
}
