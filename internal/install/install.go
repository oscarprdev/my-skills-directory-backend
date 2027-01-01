// Package install builds the one-line install commands, the install script and the skill archive.
package install

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"
	"time"
	"unicode"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
)

// Commands are the copy-paste commands shown next to each skill.
type Commands struct {
	Project string `json:"project"`
	Global  string `json:"global"`
}

// Installer builds install commands and scripts for the skills its links point to.
type Installer struct {
	links Linker
}

// New returns an Installer that opens skills through links.
func New(links Linker) *Installer {
	return &Installer{links: links}
}

// ArchiveURL is where the tar.gz of a skill is served.
func (i *Installer) ArchiveURL(name string) string {
	return i.links.SkillURL(name, ArchiveFile)
}

// Expires is when the links created now stop working, nil when they do not expire.
func (i *Installer) Expires() *time.Time {
	return i.links.Expires()
}

// Commands returns the install commands for a skill.
func (i *Installer) Commands(name string) Commands {
	return pipeToShell(i.links.SkillURL(name, ScriptFile))
}

// CategoryCommands returns the install commands for a whole category. They are empty when the
// links cannot install categories.
func (i *Installer) CategoryCommands(category string) Commands {
	categories, ok := i.links.(CategoryLinker)
	if !ok {
		return Commands{}
	}
	return pipeToShell(categories.CategoryURL(category))
}

// pipeToShell always quotes the URL: an unquoted "?" is a glob in zsh.
func pipeToShell(scriptURL string) Commands {
	base := "curl -fsSL " + shellQuote(scriptURL) + " | sh"
	return Commands{Project: base, Global: base + " -s -- --global"}
}

// commentText drops control characters, so a value placed in a "#" comment cannot start a new line.
func commentText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// shellQuote wraps s in single quotes so a POSIX shell treats it literally.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CategoryScript renders a POSIX shell script that installs every named skill of a category.
// Skills that are already installed are skipped unless --force is given. Every value is quoted.
func (i *Installer) CategoryScript(category string, names []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `#!/bin/sh
# Installs the %d skills of the %s category from My Skills Directory.
# Usage: sh install.sh [--global | --dir <path>] [--force]
set -eu

TARGET=".claude/skills"
FORCE=0

while [ $# -gt 0 ]; do
  case "$1" in
    -g|--global) TARGET="$HOME/.claude/skills" ;;
    -d|--dir) shift; TARGET="${1:?--dir needs a path}" ;;
    -f|--force) FORCE=1 ;;
    -h|--help) echo "usage: install.sh [--global | --dir <path>] [--force]"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 1 ;;
  esac
  shift
done

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -qO- "$1"; }
else
  echo "curl or wget is required" >&2
  exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
INSTALLED=0
SKIPPED=0

install_skill() {
  skill="$1"
  url="$2"
  dest="$TARGET/$skill"
  if [ -e "$dest" ] && [ "$FORCE" -ne 1 ]; then
    echo "Skipped $skill: $dest already exists (use --force to replace it)" >&2
    SKIPPED=$((SKIPPED + 1))
    return 0
  fi
  mkdir -p "$TMP/$skill"
  fetch "$url" | tar -xzf - -C "$TMP/$skill"
  mkdir -p "$TARGET"
  rm -rf "$dest"
  mv "$TMP/$skill/$skill" "$dest"
  echo "Installed $skill -> $dest"
  INSTALLED=$((INSTALLED + 1))
}

`, len(names), commentText(category))
	for _, name := range names {
		fmt.Fprintf(&b, "install_skill %s %s\n", shellQuote(name), shellQuote(i.ArchiveURL(name)))
	}
	b.WriteString("\necho \"Done: $INSTALLED installed, $SKIPPED skipped.\"\n")
	return b.String()
}

var scriptTmpl = template.Must(template.New("install").Parse(`#!/bin/sh
# Installs the "{{.Name}}" skill from My Skills Directory.
# Usage: sh install.sh [--global | --dir <path>] [--force]
set -eu

{{with .Notice}}echo {{.}} >&2
{{end}}SKILL={{.Skill}}
ARCHIVE_URL={{.ArchiveURL}}
TARGET=".claude/skills"
FORCE=0

while [ $# -gt 0 ]; do
  case "$1" in
    -g|--global) TARGET="$HOME/.claude/skills" ;;
    -d|--dir) shift; TARGET="${1:?--dir needs a path}" ;;
    -f|--force) FORCE=1 ;;
    -h|--help) echo "usage: install.sh [--global | --dir <path>] [--force]"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 1 ;;
  esac
  shift
done

DEST="$TARGET/$SKILL"
if [ -e "$DEST" ] && [ "$FORCE" -ne 1 ]; then
  echo "$DEST already exists. Re-run with --force to replace it." >&2
  exit 1
fi

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -qO- "$1"; }
else
  echo "curl or wget is required" >&2
  exit 1
fi

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
fetch "$ARCHIVE_URL" | tar -xzf - -C "$TMP"
mkdir -p "$TARGET"
rm -rf "$DEST"
mv "$TMP/$SKILL" "$DEST"
echo "Installed $SKILL -> $DEST"
`))

// Script renders the POSIX shell install script for a skill.
func (i *Installer) Script(name string) string {
	notice := ""
	if n, ok := i.links.(interface{ Notice() string }); ok {
		notice = shellQuote(n.Notice())
	}
	var b strings.Builder
	_ = scriptTmpl.Execute(&b, map[string]string{
		"Name":       commentText(name),
		"Notice":     notice,
		"Skill":      shellQuote(name),
		"ArchiveURL": shellQuote(i.ArchiveURL(name)),
	})
	return b.String()
}

// WriteArchive streams a gzipped tarball of dir with every entry under a top-level "name/" folder.
// File modes are kept so scripts stay executable after install.
func WriteArchive(w io.Writer, name, dir string) error {
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	files, _, err := fsutil.ListFiles(resolved)
	if err != nil {
		return err
	}

	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for _, f := range files {
		if err := addFile(tw, filepath.Join(resolved, filepath.FromSlash(f.Path)), path.Join(name, f.Path)); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func addFile(tw *tar.Writer, src, entry string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = entry
	hdr.Uid, hdr.Gid, hdr.Uname, hdr.Gname = 0, 0, "", ""
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}
