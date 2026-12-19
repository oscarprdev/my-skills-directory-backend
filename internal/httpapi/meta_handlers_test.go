package httpapi

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
)

func TestUpdateSkillMeta(t *testing.T) {
	root := seedSkills(t)
	h := newTestRouter(t, root)

	rec := doBody(t, h, http.MethodPatch, "/api/skills/alpha/meta", `{"category":" Go ","tags":["Errors","go","go"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	var got skillResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Category != "Go" || !reflect.DeepEqual(got.Tags, []string{"errors", "go"}) {
		t.Fatalf("unexpected response: %+v", got)
	}

	// A fresh router reading the same catalog file sees the change.
	list := do(t, newTestRouter(t, root), http.MethodGet, "/api/skills")
	var all []skillResponse
	if err := json.Unmarshal(list.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if all[0].Category != "Go" || all[1].Category != "" || len(all[1].Tags) != 0 {
		t.Fatalf("catalog not persisted: %+v", all)
	}
}

func TestUpdateSkillMetaErrors(t *testing.T) {
	h := newTestRouter(t, seedSkills(t))
	tests := []struct {
		name   string
		target string
		body   string
		want   int
	}{
		{name: "unknown skill", target: "/api/skills/nope/meta", body: `{"category":"x"}`, want: http.StatusNotFound},
		{name: "malformed body", target: "/api/skills/alpha/meta", body: `{"category":`, want: http.StatusBadRequest},
		{name: "unknown field", target: "/api/skills/alpha/meta", body: `{"colour":"red"}`, want: http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if rec := doBody(t, h, http.MethodPatch, tt.target, tt.body); rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.want, rec.Body)
			}
		})
	}
}
