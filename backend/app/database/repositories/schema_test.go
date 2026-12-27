package repositories

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// These tests align the repository SQL constants with
// 001_initial_schema.sql without needing a live MySQL server. They catch
// column typos at `go test` time.

var createTableRE = regexp.MustCompile(`(?ms)^CREATE TABLE IF NOT EXISTS (\w+) \((.*?)^\) ENGINE=`)

func loadSchemaColumns(t *testing.T) map[string]map[string]bool {
	t.Helper()
	raw, err := os.ReadFile("../migrations/001_initial_schema.sql")
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	tables := make(map[string]map[string]bool)
	for _, m := range createTableRE.FindAllStringSubmatch(string(raw), -1) {
		table := m[1]
		cols := make(map[string]bool)
		for _, line := range strings.Split(m[2], "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "--") {
				continue
			}
			upper := strings.ToUpper(line)
			if strings.HasPrefix(upper, "PRIMARY KEY") ||
				strings.HasPrefix(upper, "UNIQUE KEY") ||
				strings.HasPrefix(upper, "KEY ") ||
				strings.HasPrefix(upper, "CONSTRAINT ") {
				continue
			}
			field := strings.Fields(line)[0]
			cols[strings.ToLower(strings.Trim(field, "`"))] = true
		}
		tables[table] = cols
	}
	return tables
}

func parseColumnList(list string) []string {
	var cols []string
	for _, c := range strings.Split(list, ",") {
		c = strings.TrimSpace(c)
		c = strings.Trim(c, "`")
		if c != "" {
			cols = append(cols, strings.ToLower(c))
		}
	}
	return cols
}

func assertColumnsExist(t *testing.T, schema map[string]map[string]bool, table, context string, cols []string) {
	t.Helper()
	tableCols, ok := schema[table]
	if !ok {
		t.Errorf("%s: unknown table %q", context, table)
		return
	}
	for _, col := range cols {
		if !tableCols[col] {
			t.Errorf("%s: column %q does not exist on table %q", context, col, table)
		}
	}
}

func splitTopLevelCommas(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func TestSchemaTablesAndColumnLists(t *testing.T) {
	schema := loadSchemaColumns(t)
	if len(schema) == 0 {
		t.Fatal("parsed no tables from 001_initial_schema.sql")
	}
	for _, table := range []string{"orders", "fills", "positions", "account_snapshots"} {
		if _, ok := schema[table]; !ok {
			t.Errorf("schema is missing table %q", table)
		}
	}
	lists := []struct {
		table string
		name  string
		cols  string
	}{
		{"orders", "orderColumns", orderColumns},
		{"fills", "fillColumns", fillColumns},
		{"positions", "positionColumns", positionColumns},
		{"account_snapshots", "accountSnapshotColumns", accountSnapshotColumns},
	}
	for _, l := range lists {
		assertColumnsExist(t, schema, l.table, l.name, parseColumnList(l.cols))
	}
}

func TestStaticSQLColumnsMatchSchema(t *testing.T) {
	schema := loadSchemaColumns(t)

	insertRE := regexp.MustCompile(`(?s)^INSERT INTO (\w+) \(([^)]*)\) VALUES`)
	inserts := map[string]string{
		"insertOrderSQL":           insertOrderSQL,
		"insertFillSQL":            insertFillSQL,
		"upsertPositionSQL":        upsertPositionSQL,
		"insertAccountSnapshotSQL": insertAccountSnapshotSQL,
	}
	for name, sqlText := range inserts {
		m := insertRE.FindStringSubmatch(sqlText)
		if m == nil {
			t.Errorf("%s: could not parse INSERT column list: %s", name, sqlText)
			continue
		}
		assertColumnsExist(t, schema, m[1], name, parseColumnList(m[2]))
	}

	updateRE := regexp.MustCompile(`(?s)^UPDATE (\w+) SET (.*?) WHERE`)
	updates := map[string]string{"updateOrderSQL": updateOrderSQL}
	for name, sqlText := range updates {
		m := updateRE.FindStringSubmatch(sqlText)
		if m == nil {
			t.Errorf("%s: could not parse UPDATE SET clause: %s", name, sqlText)
			continue
		}
		var cols []string
		for _, assign := range splitTopLevelCommas(m[2]) {
			lhs := strings.TrimSpace(strings.SplitN(assign, "=", 2)[0])
			cols = append(cols, strings.ToLower(strings.Trim(lhs, "`")))
		}
		assertColumnsExist(t, schema, m[1], name, cols)
	}

	selectRE := regexp.MustCompile(`(?s)^SELECT (.+?) FROM (\w+)`)
	selects := []struct {
		name string
		sql  string
	}{
		{"selectOrderSQL", selectOrderSQL},
		{"selectOrderForUpdateSQL", selectOrderForUpdateSQL},
		{"listOrdersByAccountSQL", listOrdersByAccountSQL},
		{"selectFillSQL", selectFillSQL},
		{"listFillsByAccountSQL", listFillsByAccountSQL},
		{"selectPositionsByAccountSQL", selectPositionsByAccountSQL},
		{"listAccountSnapshotsByAccountSQL", listAccountSnapshotsByAccountSQL},
	}
	for _, s := range selects {
		m := selectRE.FindStringSubmatch(s.sql)
		if m == nil {
			t.Errorf("%s: could not parse SELECT: %s", s.name, s.sql)
			continue
		}
		assertColumnsExist(t, schema, m[2], s.name, parseColumnList(m[1]))
	}
}
