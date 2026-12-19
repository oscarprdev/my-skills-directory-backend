// Package install builds the one-line install commands, the install script and the skill archive.
package install

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/oscarprdev/my-skills-directory-backend/internal/fsutil"
)

// Commands are the copy-paste commands shown next to each skill.
type Commands struct {
	Project string `json:"project"`
	Global  string `json:"global"`
}

// Installer knows the public base URL the install commands point to.
type Installer struct {
	baseURL string
}

// New returns an Installer for the API reachable at baseURL.
func New(baseURL string) *Installer {
	return &Installer{baseURL: strings.TrimRight(baseURL, "/")}
}

// ScriptURL is where the install script for a skill is served.
func (i *Installer) ScriptURL(name string) string {
	return fmt.Sprintf("%s/api/skills/%s/install.sh", i.baseURL, name)
}

// ArchiveURL is where the tar.gz of a skill is served.
func (i *Installer) ArchiveURL(name string) string {
	return fmt.Sprintf("%s/api/skills/%s/archive.tar.gz", i.baseURL, name)
}

// Commands returns the install commands for a skill. Names are validated upstream,
// so they are safe to place in a shell command unquoted.
func (i *Installer) Commands(name string) Commands {
	base := "curl -fsSL " + i.ScriptURL(name) + " | sh"
	return Commands{Project: base, Global: base + " -s -- --global"}
}

// CategoryScriptURL is where the install script for every skill of a category is served.
func (i *Installer) CategoryScriptURL(category string) string {
	return fmt.Sprintf("%s/api/categories/%s/install.sh", i.baseURL, url.PathEscape(category))
}

// CategoryCommands returns the install commands for a whole category. The URL is quoted because
// category names can hold spaces and punctuation.
func (i *Installer) CategoryCommands(category string) Commands {
	base := "curl -fsSL " + shellQuote(i.CategoryScriptURL(category)) + " | sh"
	return Commands{Project: base, Global: base + " -s -- --global"}
}

// shellQuote wraps s in single quotes so a POSIX shell treats it literally.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// CategoryScript renders a POSIX shell script that installs every named skill of a category.
// Skills that are already installed are skipped unless --force is given. Skill names are validated
// upstream, so only the category needs quoting.
func (i *Installer) CategoryScript(category string, names []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `#!/bin/sh
# Installs the %d skills of the %s category from My Skills Directory.
# Usage: curl -fsSL %s | sh -s -- [--global | --dir <path>] [--force]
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

`, len(names), shellQuote(category), i.CategoryScriptURL(category))
	for _, name := range names {
		fmt.Fprintf(&b, "install_skill '%s' '%s'\n", name, i.ArchiveURL(name))
	}
	b.WriteString("\necho \"Done: $INSTALLED installed, $SKIPPED skipped.\"\n")
	return b.String()
}

var scriptTmpl = template.Must(template.New("install").Parse(`#!/bin/sh
# Installs the "{{.Name}}" skill from My Skills Directory.
# Usage: curl -fsSL {{.ScriptURL}} | sh -s -- [--global | --dir <path>] [--force]
set -eu

SKILL='{{.Name}}'
ARCHIVE_URL='{{.ArchiveURL}}'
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
	var b strings.Builder
	_ = scriptTmpl.Execute(&b, map[string]string{
		"Name":       name,
		"ScriptURL":  i.ScriptURL(name),
		"ArchiveURL": i.ArchiveURL(name),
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
