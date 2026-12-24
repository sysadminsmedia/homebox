package tools

import (
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func indexEntities(entities []repo.EntityOut) map[uuid.UUID]repo.EntityOut {
	byID := make(map[uuid.UUID]repo.EntityOut, len(entities))
	for _, e := range entities {
		byID[e.ID] = e
	}
	return byID
}

func isLocationEntity(e repo.EntityOut) bool {
	return e.EntityType != nil && e.EntityType.IsLocation
}

// overrideLocation returns the location e names explicitly, if it is one.
func overrideLocation(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) (repo.EntityOut, bool) {
	if e.EntitySummary.Location == nil {
		return repo.EntityOut{}, false
	}
	loc, ok := byID[e.EntitySummary.Location.ID]
	return loc, ok && isLocationEntity(loc)
}

// effectiveLocation is e's own location override, else its nearest location
// ancestor, matching EntityOut.Location as returned for a single entity.
func effectiveLocation(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) *repo.EntityOut {
	if loc, ok := overrideLocation(byID, e); ok {
		return &loc
	}
	seen := map[uuid.UUID]bool{e.ID: true}
	for e.Parent != nil && !seen[e.Parent.ID] {
		parent, ok := byID[e.Parent.ID]
		if !ok {
			break
		}
		if isLocationEntity(parent) {
			return &parent
		}
		seen[parent.ID] = true
		e = parent
	}
	return nil
}

// isUnder reports whether e sits in the subtree of the location root, placed the
// way the location tree places it: an entity follows its own location override,
// otherwise its parent, however deeply items are nested.
func isUnder(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut, root uuid.UUID) bool {
	seen := map[uuid.UUID]bool{}
	for !seen[e.ID] {
		seen[e.ID] = true
		next, ok := overrideLocation(byID, e)
		if !ok {
			if e.Parent == nil {
				return false
			}
			if next, ok = byID[e.Parent.ID]; !ok {
				return false
			}
		}
		if next.ID == root {
			return true
		}
		e = next
	}
	return false
}
