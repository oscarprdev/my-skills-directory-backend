package skills

import (
	"errors"
	"testing"
)

func TestParseSkillMD(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantFM   Frontmatter
		wantBody string
		wantErr  error
	}{
		{
			name:     "standard frontmatter",
			input:    "---\nname: my-skill\ndescription: Does things.\n---\n# Title\n",
			wantFM:   Frontmatter{Name: "my-skill", Description: "Does things."},
			wantBody: "# Title\n",
		},
		{
			name:     "windows line endings",
			input:    "---\r\nname: win\r\ndescription: CRLF file\r\n---\r\nBody\r\n",
			wantFM:   Frontmatter{Name: "win", Description: "CRLF file"},
			wantBody: "Body\n",
		},
		{
			name:     "folded multi-line description",
			input:    "---\nname: long\ndescription: >\n  First line\n  second line.\n---\n",
			wantFM:   Frontmatter{Name: "long", Description: "First line second line."},
			wantBody: "",
		},
		{
			name:     "extra fields are ignored",
			input:    "---\nname: extra\ndescription: d\nlicense: MIT\nallowed-tools: Read\n---\nok",
			wantFM:   Frontmatter{Name: "extra", Description: "d"},
			wantBody: "ok",
		},
		{
			name:     "no frontmatter",
			input:    "# Just markdown\n",
			wantBody: "# Just markdown\n",
		},
		{
			name:     "frontmatter closing at end of file",
			input:    "---\nname: eof\n---",
			wantFM:   Frontmatter{Name: "eof"},
			wantBody: "",
		},
		{
			name:    "unterminated frontmatter",
			input:   "---\nname: broken\n# Body",
			wantErr: ErrUnterminatedFrontmatter,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fm, body, err := ParseSkillMD([]byte(tt.input))
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if fm != tt.wantFM {
				t.Fatalf("frontmatter = %+v, want %+v", fm, tt.wantFM)
			}
			if body != tt.wantBody {
				t.Fatalf("body = %q, want %q", body, tt.wantBody)
			}
		})
	}
}

func TestParseSkillMDRejectsInvalidYAML(t *testing.T) {
	_, _, err := ParseSkillMD([]byte("---\nname: [unclosed\n---\n"))
	if err == nil {
		t.Fatal("expected a YAML error")
	}
}
