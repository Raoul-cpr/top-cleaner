//go:build darwin

package main

import (
	"os"
	"strings"
)

// English is the source of truth. French is selected from the locale. Keys are
// explicit rather than "translate the English string" so that a reworded
// English message cannot silently orphan its French counterpart; TestLangTables
// asserts the two tables hold exactly the same keys.
type table map[string]string

var active table

func initLang() {
	if localeIsFrench() {
		active = fr
		return
	}
	active = en
}

// localeIsFrench honours the POSIX precedence: LC_ALL beats LC_MESSAGES beats
// LANG. The first one that is set decides, even if it is not French.
func localeIsFrench() bool {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			return strings.HasPrefix(strings.ToLower(v), "fr")
		}
	}
	return false
}

func t(key string) string {
	if s, ok := active[key]; ok {
		return s
	}
	if s, ok := en[key]; ok {
		return s // active table incomplete: never print a bare key
	}
	return key
}

var en = table{
	"usage": `top-cleaner — what is eating your disk and your RAM

  top-cleaner                  overview (disk + RAM)
  top-cleaner disk [path]      disk tree, sorted by size
  top-cleaner mem              processes ranked by resident memory
  top-cleaner clean            reclaimable caches (dry run by default)
  top-cleaner clean --apply    delete, confirming target by target

disk options:  -n N (entries/level)  -d N (depth)  -j N (walkers)  --apparent  --json
mem options:   -n N  --json
clean options: --apply  --only id1,id2

Guarantees: never follows a symlink, never crosses a volume, refuses to run as
root, and only deletes paths from a closed, hardcoded list.
`,
	"error":             "error:",
	"cmd.unknown":       "unknown command: %q",
	"disk.header":       "DISK",
	"disk.usage":        "%s / %s used · %s free",
	"disk.scanned":      "%s scanned · %d files · %s",
	"disk.home":         "%s in your home directory · %s",
	"disk.denied":       "%d unreadable directories (permissions)",
	"mem.header":        "RAM",
	"mem.usage":         "%s / %s used",
	"mem.breakdown":     "apps %s · wired %s · compressed %s · file cache %s · swap %s",
	"mem.rss.1":         "RSS counts shared pages against every process that maps them:",
	"mem.rss.2":         "these numbers rank reliably, they do not add up.",
	"overview.hint":     "`top-cleaner clean` to see what can be reclaimed.",
	"clean.nothing":     "Nothing to clean.",
	"clean.total":       "reclaimable in total",
	"clean.dryrun":      "[dry run]",
	"clean.dryrun.msg":  "nothing was deleted. Re-run with %s to act.",
	"clean.need_tty":    "--apply requires an interactive terminal (confirmation cannot be scripted)",
	"clean.confirm":     "Delete %s inside %s?",
	"clean.prompt":      "  type %s to confirm, Enter to skip: ",
	"clean.skipped":     "  skipped",
	"clean.freed":       "  %s %s freed",
	"clean.freed.all":   "%s freed in total",
	"clean.refused":     "refused:",
	"clean.partial":     "partial:",
	"clean.ignored":     "ignored",
	"clean.unknown_id":  "unknown target: %s\nknown targets: %s",
	"suggest.header":    "top-cleaner does not touch these, but you can reclaim more:",
	"suggest.docker":    "the VM disk image only shrinks through Docker",
	"suggest.modcache":  "the files are read-only; go knows how to remove them properly",
	"note.device":       "regenerated the next time a device is attached",
	"note.pnpm":         "unlinks existing node_modules",
	"note.gradle":       "slow to re-download",
	"note.playwright":   "reinstall with `playwright install`",
	"refused":           "refused path",
	"err.root":          "top-cleaner refuses to run as root",
	"err.not_abs":       "%s is not an absolute path",
	"err.symlink":       "%s is a symlink",
	"err.not_dir":       "%s is not a directory",
	"err.outside":       "%s is outside %s",
	"err.protected":     "%s is protected",
	"err.volume":        "%s is on another volume",
	"err.changed":       "%s changed while it was being deleted",
	"note.browser":      "quit the browser first",
	"progress.scan":     "scanning %s · %d files · %s",
	"progress.delete":   "%s %3d%% %s · %d/%d files · %s freed",
	"clean.partial.msg": "%d items could not be deleted, first error: %v",
	"clean.denied":      "access denied by macOS:",
	"clean.denied.fix":  "To include them: System Settings → Privacy & Security → Full Disk Access,\nenable your terminal app, then restart it.",
}

var fr = table{
	"usage": `top-cleaner — ce qui occupe ton disque et ta RAM

  top-cleaner                  vue d'ensemble (disque + RAM)
  top-cleaner disk [chemin]    arbre disque trié par taille
  top-cleaner mem              processus classés par mémoire résidente
  top-cleaner clean            caches récupérables (simulation par défaut)
  top-cleaner clean --apply    supprime, après confirmation cible par cible

options disk:  -n N (entrées/niveau)  -d N (profondeur)  -j N (walkers)  --apparent  --json
options mem:   -n N  --json
options clean: --apply  --only id1,id2

Garanties: ne suit jamais un lien symbolique, ne franchit jamais un volume,
refuse de tourner en root, ne supprime que des chemins d'une liste fermée.
`,
	"error":             "erreur:",
	"cmd.unknown":       "commande inconnue: %q",
	"disk.header":       "DISQUE",
	"disk.usage":        "%s / %s utilisés · %s libres",
	"disk.scanned":      "%s analysés · %d fichiers · %s",
	"disk.home":         "%s dans ton dossier perso · %s",
	"disk.denied":       "%d dossiers illisibles (permissions)",
	"mem.header":        "RAM",
	"mem.usage":         "%s / %s utilisés",
	"mem.breakdown":     "apps %s · wired %s · compressé %s · cache fichiers %s · swap %s",
	"mem.rss.1":         "Le RSS compte les pages partagées pour chaque processus:",
	"mem.rss.2":         "ces chiffres classent fiablement, ils ne s'additionnent pas.",
	"overview.hint":     "`top-cleaner clean` pour voir ce qui est récupérable.",
	"clean.nothing":     "Rien à nettoyer.",
	"clean.total":       "récupérables au total",
	"clean.dryrun":      "[simulation]",
	"clean.dryrun.msg":  "aucune suppression effectuée. Relance avec %s pour agir.",
	"clean.need_tty":    "--apply exige un terminal interactif (la confirmation ne peut pas être scriptée)",
	"clean.confirm":     "Supprimer %s dans %s ?",
	"clean.prompt":      "  tape %s pour confirmer, Entrée pour passer: ",
	"clean.skipped":     "  passé",
	"clean.freed":       "  %s %s libérés",
	"clean.freed.all":   "%s libérés au total",
	"clean.refused":     "refusé:",
	"clean.partial":     "partiel:",
	"clean.ignored":     "ignoré",
	"clean.unknown_id":  "cible inconnue: %s\ncibles connues: %s",
	"suggest.header":    "top-cleaner n'y touche pas, mais tu peux récupérer plus:",
	"suggest.docker":    "l'image disque de la VM ne se réduit qu'à travers Docker",
	"suggest.modcache":  "les fichiers sont en lecture seule, go sait les retirer proprement",
	"note.device":       "regénéré au prochain branchement d'appareil",
	"note.pnpm":         "délie les node_modules existants",
	"note.gradle":       "retéléchargement long",
	"note.playwright":   "réinstaller via `playwright install`",
	"refused":           "chemin refusé",
	"err.root":          "top-cleaner refuse de tourner en root",
	"err.not_abs":       "%s n'est pas un chemin absolu",
	"err.symlink":       "%s est un lien symbolique",
	"err.not_dir":       "%s n'est pas un dossier",
	"err.outside":       "%s est hors de %s",
	"err.protected":     "%s est protégé",
	"err.volume":        "%s est sur un autre volume",
	"err.changed":       "%s a changé pendant la suppression",
	"note.browser":      "quitte d'abord le navigateur",
	"progress.scan":     "analyse de %s · %d fichiers · %s",
	"progress.delete":   "%s %3d%% %s · %d/%d fichiers · %s libérés",
	"clean.partial.msg": "%d éléments n'ont pas pu être supprimés, première erreur: %v",
	"clean.denied":      "accès bloqué par macOS:",
	"clean.denied.fix":  "Pour les inclure: Réglages Système → Confidentialité et sécurité → Accès complet au disque,\nactive ton terminal, puis relance-le.",
}
