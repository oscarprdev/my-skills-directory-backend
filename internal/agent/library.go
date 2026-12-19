package agent

import (
	"github.com/oscarprdev/my-skills-directory/backend/internal/catalog"
	"github.com/oscarprdev/my-skills-directory/backend/internal/skills"
)

// LibrarySkill is what the agent sees about an existing skill.
type LibrarySkill struct {
	Name        string
	Description string
	Category    string
	Tags        []string
}

// Library gives the agent read access to the skills already in the directory,
// so it can reuse categories and follow the house style.
type Library interface {
	List() ([]LibrarySkill, error)
	ReadFile(skill, path string) ([]byte, error)
}

type repoLibrary struct {
	repo    *skills.Repository
	catalog *catalog.Store
}

// NewLibrary adapts the skills repository and catalog to the Library interface.
func NewLibrary(repo *skills.Repository, cat *catalog.Store) Library {
	return &repoLibrary{repo: repo, catalog: cat}
}

func (l *repoLibrary) List() ([]LibrarySkill, error) {
	list, err := l.repo.List()
	if err != nil {
		return nil, err
	}
	out := make([]LibrarySkill, 0, len(list))
	for _, s := range list {
		meta := l.catalog.Get(s.Name)
		out = append(out, LibrarySkill{Name: s.Name, Description: s.Description, Category: meta.Category, Tags: meta.Tags})
	}
	return out, nil
}

func (l *repoLibrary) ReadFile(skill, path string) ([]byte, error) {
	return l.repo.ReadFile(skill, path)
}
