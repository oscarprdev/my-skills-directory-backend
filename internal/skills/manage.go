package skills

import (
	"fmt"
	"os"
	"path/filepath"
)

// Rename moves a skill to a new folder name and sets the name in its SKILL.md, so folder and
// metadata keep agreeing. The new name must be kebab-case and free.
func (r *Repository) Rename(oldName, newName string) error {
	dir, err := r.Dir(oldName)
	if err != nil {
		return err
	}
	if !ValidNewName(newName) {
		return ErrInvalidName
	}
	if oldName == newName {
		return nil
	}
	dest := filepath.Join(r.root, newName)
	if _, err := os.Lstat(dest); err == nil {
		return ErrExists
	}
	if err := os.Rename(dir, dest); err != nil {
		return fmt.Errorf("rename skill: %w", err)
	}
	if err := setSkillName(filepath.Join(dest, SkillFile), newName); err != nil {
		_ = os.Rename(dest, dir) // put it back rather than leave a half-renamed skill
		return err
	}
	return nil
}

// Delete removes a skill and every file in it.
func (r *Repository) Delete(name string) error {
	dir, err := r.Dir(name)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("delete skill: %w", err)
	}
	return nil
}
