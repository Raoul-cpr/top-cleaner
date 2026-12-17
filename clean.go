//go:build darwin

package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
)

// Target is a directory whose contents are known to be regenerable. The set is
// closed and hardcoded: top-cleaner takes no user-supplied path to delete, so
// there is no input that can widen its blast radius.
type Target struct {
	ID   string
	Path string // absolute, always under $HOME
	Note string // translation key, when regenerating has a real cost
}

// Suggestion is something worth reclaiming that top-cleaner will not touch
// itself, because the safe way to do it belongs to another tool.
type Suggestion struct {
	Path string
	Cmd  string
	Why  string // translation key
}

func registry(home string) []Target {
	j := func(parts ...string) string { return filepath.Join(append([]string{home}, parts...)...) }

	return []Target{
		{ID: "trash", Path: j(".Trash")},
		{ID: "xcode-derived", Path: j("Library", "Developer", "Xcode", "DerivedData")},
		{ID: "xcode-devicesupport", Path: j("Library", "Developer", "Xcode", "iOS DeviceSupport"), Note: "note.device"},
		{ID: "simulator-caches", Path: j("Library", "Developer", "CoreSimulator", "Caches")},
		{ID: "go-build", Path: j("Library", "Caches", "go-build")},
		{ID: "npm", Path: j(".npm", "_cacache")},
		{ID: "yarn", Path: j("Library", "Caches", "Yarn")},
		{ID: "yarn-berry", Path: j(".yarn", "berry", "cache")},
		{ID: "pnpm", Path: j("Library", "pnpm", "store"), Note: "note.pnpm"},
		{ID: "bun", Path: j(".bun", "install", "cache")},
		{ID: "deno", Path: j("Library", "Caches", "deno")},
		{ID: "pip", Path: j("Library", "Caches", "pip")},
		{ID: "uv", Path: j(".cache", "uv")}, // uv uses the XDG path on macOS too
		{ID: "uv-old", Path: j("Library", "Caches", "uv")},
		{ID: "cargo", Path: j(".cargo", "registry", "cache")},
		{ID: "gradle", Path: j(".gradle", "caches"), Note: "note.gradle"},
		{ID: "cocoapods", Path: j("Library", "Caches", "CocoaPods")},
		{ID: "homebrew", Path: j("Library", "Caches", "Homebrew")},
		{ID: "playwright", Path: j("Library", "Caches", "ms-playwright"), Note: "note.playwright"},
		{ID: "puppeteer", Path: j(".cache", "puppeteer")},
		{ID: "electron", Path: j("Library", "Caches", "electron")},
		// Not everyone is a developer: without these, most Macs have nothing to clean.
		{ID: "chrome", Path: j("Library", "Caches", "Google", "Chrome"), Note: "note.browser"},
		{ID: "firefox", Path: j("Library", "Caches", "Firefox"), Note: "note.browser"},
		{ID: "brave", Path: j("Library", "Caches", "BraveSoftware"), Note: "note.browser"},
		{ID: "edge", Path: j("Library", "Caches", "Microsoft Edge"), Note: "note.browser"},
	}
}

func suggestions(home string) []Suggestion {
	s := []Suggestion{
		{Path: filepath.Join(home, "Library", "Containers", "com.docker.docker"),
			Cmd: "docker system prune -a", Why: "suggest.docker"},
	}
	// Ask the toolchain where the module cache is: under a version manager it is
	// not $HOME/go/pkg/mod, and reporting the wrong directory's size next to
	// `go clean -modcache` would be a lie.
	if p := goModCache(); p != "" {
		s = append(s, Suggestion{Path: p, Cmd: "go clean -modcache", Why: "suggest.modcache"})
	}
	return s
}

func goModCache() string {
	out, err := cCommand("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

type found struct {
	Target
	Size  int64
	Files int64
}

// checkIDs rejects any --only value that names no target, listing what exists.
func checkIDs(filter map[string]bool, targets []Target) error {
	known := make(map[string]bool, len(targets))
	ids := make([]string, 0, len(targets))
	for _, tgt := range targets {
		known[tgt.ID] = true
		ids = append(ids, tgt.ID)
	}
	var bad []string
	for id := range filter {
		if !known[id] {
			bad = append(bad, id)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	sort.Strings(bad)
	sort.Strings(ids)
	return fmt.Errorf(t("clean.unknown_id"), strings.Join(bad, ", "), strings.Join(ids, ", "))
}

func cmdClean(args []string) error {
	fs := newFlagSet("clean")
	apply := fs.Bool("apply", false, "delete for real (otherwise: dry run)")
	only := fs.String("only", "", "restrict to these targets, comma separated")
	if err := fs.Parse(args); err != nil {
		return err
	}

	// Say it once, rather than refusing every target and concluding "nothing".
	if os.Geteuid() == 0 {
		return refuse("err.root")
	}
	home, err := HomeDir()
	if err != nil {
		return err
	}

	filter := map[string]bool{}
	for _, id := range strings.Split(*only, ",") {
		if id = strings.TrimSpace(id); id != "" {
			filter[id] = true
		}
	}
	// A typo in --only must not look like "nothing to clean".
	if err := checkIDs(filter, registry(home)); err != nil {
		return err
	}

	var hits []found
	var denied, ignored []string
	var total int64
	var scanned Counter
	var current atomic.Value
	current.Store("")
	stop := startProgress(func() string {
		return fmt.Sprintf(t("progress.scan"), current.Load(), scanned.files.Load(), humanize(scanned.bytes.Load()))
	})
	for _, tgt := range registry(home) {
		if len(filter) > 0 && !filter[tgt.ID] {
			continue
		}
		real, err := ValidatePath(tgt.Path)
		if err != nil {
			if errors.Is(err, ErrRefused) {
				// A registry bug, or a cache the user moved behind a symlink.
				ignored = append(ignored, fmt.Sprintf("%s: %v", tgt.ID, err))
			} else if errors.Is(err, os.ErrPermission) {
				denied = append(denied, tgt.ID)
			}
			continue // most often: does not exist
		}
		tgt.Path = real
		current.Store(tgt.ID)
		size, files, err := Measure(real, &scanned)
		if errors.Is(err, os.ErrPermission) {
			denied = append(denied, tgt.ID)
		}
		if err != nil || size == 0 {
			continue
		}
		hits = append(hits, found{Target: tgt, Size: size, Files: files})
		total += size
	}
	stop()

	for _, msg := range ignored {
		fmt.Fprintf(os.Stderr, "%s  %s\n", warn(t("clean.ignored")), msg)
	}
	if len(denied) > 0 {
		fmt.Fprintf(os.Stderr, "\n%s %s\n%s\n", warn(t("clean.denied")), strings.Join(denied, ", "), t("clean.denied.fix"))
	}

	if len(hits) == 0 {
		if len(denied) == 0 {
			fmt.Println(t("clean.nothing"))
		}
		printSuggestions(os.Stdout, home)
		return nil
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Size > hits[j].Size })

	fmt.Println()
	for _, h := range hits {
		note := ""
		if h.Note != "" {
			note = dim("  — " + t(h.Note))
		}
		fmt.Printf("  %10s  %-22s %s%s\n", bold(humanize(h.Size)), h.ID, dim(tildify(h.Path, home)), note)
	}
	fmt.Printf("\n  %10s  %s\n", bold(humanize(total)), t("clean.total"))

	if !*apply {
		fmt.Printf("\n%s %s\n", warn(t("clean.dryrun")), fmt.Sprintf(t("clean.dryrun.msg"), bold("--apply")))
		printSuggestions(os.Stdout, home)
		return nil
	}

	if !isTTY(os.Stdin) {
		return errors.New(t("clean.need_tty"))
	}

	fmt.Println()
	var freed int64
	in := bufio.NewScanner(os.Stdin)
	for _, h := range hits {
		fmt.Printf(t("clean.confirm")+"\n", bold(humanize(h.Size)), tildify(h.Path, home))
		fmt.Printf(t("clean.prompt"), bold(h.ID))
		if !in.Scan() {
			break
		}
		if strings.TrimSpace(in.Text()) != h.ID {
			fmt.Println(dim(t("clean.skipped")))
			continue
		}
		// Re-validate: the tree may have changed since we measured it.
		real, err := ValidatePath(h.Path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s %v\n", warn(t("clean.refused")), err)
			continue
		}
		var done Counter
		stop := startProgress(func() string {
			files := done.files.Load()
			frac := fraction(files, h.Files)
			return fmt.Sprintf(t("progress.delete"), progressBar(frac, 20), int(frac*100),
				h.ID, files, h.Files, humanize(done.bytes.Load()))
		})
		n, failed, err := DeleteContents(real, &done)
		stop()
		freed += n
		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s %s\n", warn(t("clean.partial")), fmt.Sprintf(t("clean.partial.msg"), failed, err))
		}
		fmt.Printf(t("clean.freed")+"\n", ok("✓"), humanize(n))
	}
	fmt.Printf("\n  "+t("clean.freed.all")+"\n", bold(humanize(freed)))
	printSuggestions(os.Stdout, home)
	return nil
}

func printSuggestions(w io.Writer, home string) {
	var live []Suggestion
	for _, s := range suggestions(home) {
		if fi, err := os.Lstat(s.Path); err == nil && fi.IsDir() {
			live = append(live, s)
		}
	}
	if len(live) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s\n", dim(t("suggest.header")))
	for _, s := range live {
		var c Counter
		stop := startProgress(func() string {
			return fmt.Sprintf(t("progress.scan"), tildify(s.Path, home), c.files.Load(), humanize(c.bytes.Load()))
		})
		size, _, err := Measure(s.Path, &c)
		stop()
		label := humanize(size)
		if err != nil {
			label = "?" // unreadable: no size is better than a wrong one
		}
		fmt.Fprintf(w, "  %10s  %s\n            %s\n            %s\n",
			label, bold(s.Cmd), dim(tildify(s.Path, home)), dim(t(s.Why)))
	}
}
