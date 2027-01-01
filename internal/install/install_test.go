package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oscarprdev/my-skills-directory-backend/internal/links"
)

func newInstaller(t *testing.T, baseURL string) *Installer {
	t.Helper()
	signer, err := links.NewSigner("", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return New(NewSignedLinks(baseURL, "", signer))
}

func TestCommands(t *testing.T) {
	got := newInstaller(t, "http://localhost:8080/").Commands("go-errors")
	wantPrefix := "curl -fsSL 'http://localhost:8080/api/skills/go-errors/install.sh?t="
	if !strings.HasPrefix(got.Project, wantPrefix) || !strings.HasSuffix(got.Project, "' | sh") {
		t.Fatalf("Project = %q, want %q...", got.Project, wantPrefix)
	}
	if got.Global != got.Project+" -s -- --global" {
		t.Fatalf("Global = %q", got.Global)
	}
}

func TestScriptEmbedsSkillAndArchiveURL(t *testing.T) {
	script := newInstaller(t, "https://skills.example.com").Script("readme-writer")
	for _, want := range []string{
		"#!/bin/sh",
		"SKILL='readme-writer'",
		"ARCHIVE_URL='https://skills.example.com/api/skills/readme-writer/archive.tar.gz?t=",
		"--global",
		"--force",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script is missing %q", want)
		}
	}
}

func TestWriteArchiveKeepsLayoutAndModes(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "SKILL.md"), "# skill", 0o644)
	mustWrite(t, filepath.Join(dir, "scripts", "run.sh"), "echo hi", 0o755)
	mustWrite(t, filepath.Join(dir, ".DS_Store"), "junk", 0o644)

	var buf bytes.Buffer
	if err := WriteArchive(&buf, "demo", dir); err != nil {
		t.Fatalf("WriteArchive: %v", err)
	}

	entries := readArchive(t, &buf)
	if len(entries) != 2 {
		t.Fatalf("entries = %v, want 2 files", entries)
	}
	if entries["demo/SKILL.md"].content != "# skill" {
		t.Fatalf("SKILL.md content = %q", entries["demo/SKILL.md"].content)
	}
	if mode := entries["demo/scripts/run.sh"].mode; mode&0o111 == 0 {
		t.Fatalf("script lost its exec bit: %o", mode)
	}
}

type archived struct {
	content string
	mode    int64
}

func readArchive(t *testing.T, r io.Reader) map[string]archived {
	t.Helper()
	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]archived{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		out[hdr.Name] = archived{content: string(data), mode: hdr.Mode}
	}
	return out
}

func mustWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
