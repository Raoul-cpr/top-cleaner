//go:build darwin

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

const version = "0.2.0"

func main() {
	initLang()
	initColor()
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, red(t("error")), err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return cmdOverview(nil)
	}
	switch args[0] {
	case "disk":
		return cmdDisk(args[1:])
	case "mem":
		return cmdMem(args[1:])
	case "clean":
		return cmdClean(args[1:])
	case "version", "--version", "-v":
		fmt.Println("top-cleaner", version)
		return nil
	case "help", "--help", "-h":
		fmt.Fprint(os.Stderr, t("usage"))
		return nil
	}
	if strings.HasPrefix(args[0], "-") {
		return cmdOverview(args)
	}
	fmt.Fprint(os.Stderr, t("usage"))
	return fmt.Errorf(t("cmd.unknown"), args[0])
}

func rootArg(arg string) (string, error) {
	if arg != "" {
		return arg, nil
	}
	return HomeDir()
}

func cmdDisk(args []string) error {
	fs := newFlagSet("disk")
	n := fs.Int("n", 12, "entries per level")
	depth := fs.Int("d", 1, "display depth")
	apparent := fs.Bool("apparent", false, "apparent size (st_size) instead of allocated blocks")
	asJSON := fs.Bool("json", false, "JSON output")
	par := fs.Int("j", 0, "concurrent walkers (0 = auto)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	root, err := rootArg(fs.Arg(0))
	if err != nil {
		return err
	}
	tree, sc, elapsed, err := scan(root, *apparent, *par)
	if err != nil {
		return err
	}
	Prune(tree, *depth, *n)

	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(tree)
	}
	home, _ := HomeDir()
	u, _ := VolumeUsage(root)

	fmt.Println()
	fmt.Printf("  %s  %s\n", bold(t("disk.header")), tildify(tree.Path, home))
	printVolume(u)
	fmt.Printf("  %s\n\n", dim(fmt.Sprintf(t("disk.scanned"),
		humanize(tree.Size), tree.Files, elapsed.Round(time.Millisecond))))
	RenderTree(os.Stdout, tree, "  ")
	if d := sc.Denied(); d > 0 {
		fmt.Printf("\n  %s\n", dim(fmt.Sprintf(t("disk.denied"), d)))
	}
	return nil
}

func printVolume(u Usage) {
	if u.Total == 0 {
		return
	}
	frac := float64(u.Used) / float64(u.Total)
	fmt.Printf("  %s %s\n", bar(frac, 24),
		fmt.Sprintf(t("disk.usage"), bold(humanize(u.Used)), humanize(u.Total), bold(humanize(u.Free))))
}

func cmdMem(args []string) error {
	fs := newFlagSet("mem")
	n := fs.Int("n", 12, "processes shown")
	asJSON := fs.Bool("json", false, "JSON output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	m, err := ReadMemStats()
	if err != nil {
		return err
	}
	procs, err := TopProcs(*n)
	if err != nil {
		return err
	}
	if *asJSON {
		return json.NewEncoder(os.Stdout).Encode(struct {
			Stats MemStats `json:"stats"`
			Procs []Proc   `json:"procs"`
		}{m, procs})
	}
	printMem(m, procs)
	return nil
}

func printMem(m MemStats, procs []Proc) {
	fmt.Println()
	fmt.Printf("  %s\n", bold(t("mem.header")))
	frac := float64(m.Used()) / float64(m.Total)
	fmt.Printf("  %s %s\n", bar(frac, 24),
		fmt.Sprintf(t("mem.usage"), bold(humanize(m.Used())), humanize(m.Total)))
	fmt.Printf("  %s\n\n", dim(fmt.Sprintf(t("mem.breakdown"),
		humanize(m.App), humanize(m.Wired), humanize(m.Compressed), humanize(m.Cached), humanize(m.SwapUsed))))

	for i, p := range procs {
		branch := "├─ "
		if i == len(procs)-1 {
			branch = "└─ "
		}
		count := ""
		if p.Count > 1 {
			count = dim(fmt.Sprintf("  ×%d", p.Count))
		}
		fmt.Printf("  %s%9s  %s%s\n", dim(branch), bold(humanize(p.RSS)), p.Name, count)
	}
	fmt.Printf("\n  %s\n  %s\n", dim(t("mem.rss.1")), dim(t("mem.rss.2")))
}

func cmdOverview(args []string) error {
	fs := newFlagSet("top-cleaner")
	n := fs.Int("n", 8, "entries shown")
	if err := fs.Parse(args); err != nil {
		return err
	}
	home, err := HomeDir()
	if err != nil {
		return err
	}
	tree, _, elapsed, err := scan(home, false, 0)
	if err != nil {
		return err
	}
	Prune(tree, 1, *n)

	u, _ := VolumeUsage(home)
	fmt.Println()
	fmt.Printf("  %s  %s\n", bold(t("disk.header")), tildify(tree.Path, home))
	printVolume(u)
	fmt.Printf("  %s\n\n", dim(fmt.Sprintf(t("disk.home"),
		humanize(tree.Size), elapsed.Round(time.Millisecond))))
	RenderTree(os.Stdout, tree, "  ")

	m, err := ReadMemStats()
	if err != nil {
		return err
	}
	procs, err := TopProcs(*n)
	if err != nil {
		return err
	}
	printMem(m, procs)

	fmt.Printf("\n  %s\n\n", dim(t("overview.hint")))
	return nil
}

func scan(root string, apparent bool, par int) (*Node, *Scanner, time.Duration, error) {
	start := time.Now()
	home, _ := HomeDir()
	sc, err := NewScanner(root, apparent, par)
	if err != nil {
		return nil, nil, 0, err
	}
	stop := startProgress(func() string {
		return fmt.Sprintf(t("progress.scan"), tildify(root, home), sc.count.files.Load(), humanize(sc.count.bytes.Load()))
	})
	tree := sc.Scan(root)
	stop()
	return tree, sc, time.Since(start), nil
}
