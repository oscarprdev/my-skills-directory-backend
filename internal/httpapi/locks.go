package httpapi

import (
	"hash/fnv"
	"slices"
	"strings"
	"sync"
)

// nameLocks serializes everything that changes a private skill or its published copy. It is
// held across load, check and write when publishing, and across unpublish and delete, so a
// publish that races with a removal either finishes first and is then removed, or finds the
// skill gone.
//
// Locks are striped by skill name, whatever the user: users who share a workspace share the
// folder too. They work within one process, which is how the service runs. Never hold one
// while writing a response: a slow client would keep others waiting.
type nameLocks struct{ stripes [64]sync.Mutex }

// lock takes the locks of every name and returns the function that releases them.
func (l *nameLocks) lock(names ...string) (unlock func()) {
	indexes := make([]int, len(names))
	for i, name := range names {
		h := fnv.New32a()
		h.Write([]byte(strings.ToLower(name))) // some disks ignore case
		indexes[i] = int(h.Sum32() % uint32(len(l.stripes)))
	}
	slices.Sort(indexes) // one order for everybody, so two renames cannot deadlock
	indexes = slices.Compact(indexes)
	for _, i := range indexes {
		l.stripes[i].Lock()
	}
	return func() {
		for _, i := range indexes {
			l.stripes[i].Unlock()
		}
	}
}
