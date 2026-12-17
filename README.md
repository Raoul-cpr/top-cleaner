# top-cleaner

See what is eating your disk and your RAM, in one command. macOS, Go, no dependencies.

```
top-cleaner                  overview (disk + RAM)
top-cleaner disk [path]      disk tree, sorted by size
top-cleaner mem              processes ranked by resident memory
top-cleaner clean            reclaimable caches (dry run by default)
top-cleaner clean --apply    delete, confirming target by target
```

```
  DISK  ~
  ██████████████████████░░  454 GB / 494 GB used · 40.9 GB free
  268 GB scanned · 3740784 files · 2m2s

  ├─    119 GB  Library
  ├─   48.2 GB  development
  ├─   33.4 GB  .npm
  └─   15.3 GB  Downloads

  RAM
  ████████████████████░░░░  14.6 GB / 17.2 GB used
  apps 3.2 GB · wired 3.8 GB · compressed 7.5 GB · file cache 1.9 GB · swap 35.2 GB

  ├─    2.7 GB  Code Helper (Plugin)  ×53
  ├─    1.6 GB  Google Chrome Helper (Renderer)  ×14
  └─    1.0 GB  com.apple.Virtualization.VirtualMachine
```

## Install

```sh
go install github.com/Raoul-cpr/top-cleaner@latest
```

Or with Homebrew:

```sh
brew install Raoul-cpr/tap/top-cleaner
```

Or from source (Go 1.22, pinned in `.tool-versions`):

```sh
git clone https://github.com/Raoul-cpr/top-cleaner
cd top-cleaner && go build -o top-cleaner . && go test ./...
```

`make universal` builds `dist/top-cleaner`, a single binary for both Intel and
Apple Silicon Macs that needs no Go toolchain on the target machine.

## Full Disk Access

macOS hides some directories, `~/.Trash` first among them, from terminals that
lack Full Disk Access. `clean` lists the targets it was denied instead of
treating them as empty. To include them: System Settings → Privacy & Security →
Full Disk Access, enable your terminal app, then restart it.

## macOS only

Disk sizing uses APFS block accounting, memory statistics come from `vm_stat`,
and the cache registry names macOS paths. The binary builds on every platform
but refuses to run anywhere else, with a clear message rather than a wall of
type errors.

## Safety

The threat model is simple: a tool that deletes, run tired, at 2am. Every rule
is a veto, and there is no flag to override any of them.

- **Closed list.** `clean` takes no path argument. It knows only the targets
  hardcoded in `clean.go`. No user input can widen the blast radius.
- **Never a symlink.** Symlinks are never followed, neither when scanning nor
  when deleting. Emptying a link's "contents" would empty its target's.
- **Never another volume.** Scanning and deletion stop at the first filesystem
  boundary (`st_dev` comparison), at every level of the tree.
- **Never as root.** `euid == 0` is an immediate refusal.
- **Confined to `$HOME`.** After symlink resolution the path must be strictly
  below `$HOME`. `Documents`, `Desktop`, `Downloads`, `.ssh`,
  `Library/Application Support`, iCloud Drive and others are protected on top.
- **Dry run by default.** `--apply` is required to act, demands an interactive
  terminal (a confirmation cannot be scripted), and asks you to type each
  target's exact id. The path is re-validated immediately before the unlink.

`safety_test.go` exercises these rules, including a canary: a symlink
`~/Library/Caches/x → ~/Documents` must not destroy `~/Documents`.

## Measurement

**Disk.** Parallel walk (`-j`, default `NumCPU × 8`). The work is blocked in
`readdir`/`lstat`, not in the CPU: sizing the pool to the core count leaves the
SSD queue starved.

Sizes are the space **actually allocated** (`st_blocks × 512`), like `du`, not
the apparent size — `--apparent` switches. Hardlinked files are counted once
(deduplicated on `dev`+`inode`). Cloud placeholder directories (iCloud,
OneDrive, …) are skipped: listing them would trigger a download.

**Progress.** Scans and deletions draw a live status line on stderr, only when
it is a terminal. The deletion bar counts files. The "freed" figure ignores
files still hardlinked from elsewhere, so it can be lower than the estimate.

**RAM.** `vm_stat` for the breakdown (apps / wired / compressed / file cache),
`ps` for processes, aggregated by name: 53 `Code Helper (Plugin)` become one
line.

RSS counts shared pages against every process that maps them. These numbers
**rank** reliably; they do not **add up**.

## What `clean` will not touch

Some things are better reclaimed by the tool that created them. `clean` reports
them, with the command, and never runs it:

- the Go module cache → `go clean -modcache` (the files are read-only). The
  path comes from `go env GOMODCACHE`, never assumed: under a version manager
  it is not `~/go/pkg/mod`. If `go` is not resolvable the suggestion disappears
  rather than showing the size of the wrong directory.
- the Docker VM disk image → `docker system prune -a`

## Language

English by default, French when the locale asks for it (`LC_ALL`, `LC_MESSAGES`
or `LANG` starting with `fr`). Tests assert the two message tables hold the same
keys with the same format verbs, so a translation cannot silently drift.

## License

MIT
