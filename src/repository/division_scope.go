package repository

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DivisionScope limits a query to the divisions (class rows) a caller may
// see. All means the whole school; otherwise only ClassIDs, and an empty
// list matches nothing.
type DivisionScope struct {
	All      bool
	ClassIDs []string
}

// AllDivisions is the scope of staff who see the whole school.
var AllDivisions = DivisionScope{All: true}

// Has reports whether the scope includes the division.
func (d DivisionScope) Has(classID string) bool {
	if d.All {
		return true
	}
	for _, id := range d.ClassIDs {
		if id == classID {
			return true
		}
	}
	return false
}

// apply adds the scope to a query on the given class column.
func (d DivisionScope) apply(q *gorm.DB, column string) *gorm.DB {
	if d.All {
		return q
	}
	if len(d.ClassIDs) == 0 {
		return q.Where("1 = 0")
	}
	vals := make([]interface{}, len(d.ClassIDs))
	for i, id := range d.ClassIDs {
		vals[i] = id
	}
	return q.Where(clause.IN{Column: clause.Column{Name: column, Raw: true}, Values: vals})
}
