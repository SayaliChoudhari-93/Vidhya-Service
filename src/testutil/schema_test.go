package testutil_test

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"

	"vidhya-service/src/testutil"
)

// These tests compare the Go models with the schema the Liquibase changelogs
// build. They need Postgres (VIDHYA_TEST_DATABASE_URL); on SQLite the schema
// is generated from the models, so there is nothing to compare.

func requirePostgres(t *testing.T) {
	t.Helper()
	if !testutil.UsingPostgres() {
		t.Skip("set " + testutil.PostgresURLEnv + " to compare models with the migrated schema")
	}
}

type column struct {
	nullable   bool
	hasDefault bool
}

// Every model field maps to a column, and every NOT NULL column without a
// default maps to a model field (otherwise inserts from the app would fail).
func TestModelsMatchMigratedSchema(t *testing.T) {
	requirePostgres(t)
	db := testutil.NewDB(t)

	var rows []struct {
		TableName, ColumnName, IsNullable string
		ColumnDefault                     *string
	}
	require.NoError(t, db.Raw(`SELECT table_name, column_name, is_nullable, column_default
		FROM information_schema.columns WHERE table_schema = 'public'`).Scan(&rows).Error)
	tables := map[string]map[string]column{}
	for _, r := range rows {
		if tables[r.TableName] == nil {
			tables[r.TableName] = map[string]column{}
		}
		tables[r.TableName][r.ColumnName] = column{nullable: r.IsNullable == "YES", hasDefault: r.ColumnDefault != nil}
	}

	var problems []string
	cache := &sync.Map{}
	for _, m := range testutil.AllModels() {
		s, err := schema.Parse(m, cache, schema.NamingStrategy{})
		require.NoError(t, err)
		cols, ok := tables[s.Table]
		if !ok {
			problems = append(problems, "table "+s.Table+" is not created by any changelog")
			continue
		}
		mapped := map[string]bool{}
		for _, f := range s.Fields {
			if f.DBName == "" {
				continue
			}
			mapped[f.DBName] = true
			if _, ok := cols[f.DBName]; !ok {
				problems = append(problems, s.Table+"."+f.DBName+" is in the model but not in the schema")
			}
		}
		for name, c := range cols {
			if !mapped[name] && !c.nullable && !c.hasDefault {
				problems = append(problems, s.Table+"."+name+" is NOT NULL without a default but no model field sets it")
			}
		}
	}
	sort.Strings(problems)
	require.Empty(t, problems)
}

// Every changeset in sql/changelogs has been applied to the template, so the
// tests really run on the latest schema.
func TestEveryChangesetIsApplied(t *testing.T) {
	requirePostgres(t)
	db := testutil.NewDB(t)

	files, err := filepath.Glob("../../sql/changelogs/*.sql")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	want := map[string]bool{}
	for _, f := range files {
		body, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, line := range strings.Split(string(body), "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "--changeset "); ok {
				author, id, _ := strings.Cut(strings.Fields(rest)[0], ":")
				want[author+":"+id] = true
			}
		}
	}

	var applied []struct{ Author, ID string }
	require.NoError(t, db.Raw(`SELECT author, id FROM databasechangelog`).Scan(&applied).Error)
	got := map[string]bool{}
	for _, a := range applied {
		got[a.Author+":"+a.ID] = true
	}
	for cs := range want {
		require.True(t, got[cs], "changeset %s has not been applied: run Liquibase update on the test database", cs)
	}
}
