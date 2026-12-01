package main

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

type Column struct {
	Name string
	Type string
	PK   bool
	FK   bool
}

type Table struct {
	Name   string
	Cols   map[string]*Column
	FKs    []FK
	PKList []string
}

type FK struct {
	Col       string
	RefTable  string
	RefColumn string
}

func mapType(t string) string {
	switch strings.ToUpper(t) {
	case "TEXT":
		return "String"
	case "INTEGER":
		return "Int"
	case "REAL":
		return "Float"
	default:
		return "String"
	}
}

func parse(sql string) map[string]*Table {
	tables := map[string]*Table{}
	reTable := regexp.MustCompile(`(?is)CREATE\s+TABLE\s+IF\s+NOT\s+EXISTS\s+"([^"]+)"\s*\((.*?)\);`)
	matches := reTable.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		name := m[1]
		body := m[2]
		t := &Table{Name: name, Cols: map[string]*Column{}}
		// columns
		lines := splitBody(body)
		reCol := regexp.MustCompile(`^\s*"([^"]+)"\s+([A-Za-z]+)`)
		for _, line := range lines {
			if mm := reCol.FindStringSubmatch(line); mm != nil {
				colName := mm[1]
				colType := mapType(mm[2])
				col := &Column{Name: colName, Type: colType}
				if strings.Contains(strings.ToUpper(line), "PRIMARY KEY") {
					col.PK = true
				}
				t.Cols[colName] = col
			}
		}
		// table-level PK
		rePK := regexp.MustCompile(`(?is)PRIMARY\s+KEY\s*\(([^)]+)\)`)
		if pm := rePK.FindStringSubmatch(body); pm != nil {
			parts := strings.Split(pm[1], ",")
			for _, p := range parts {
				cn := strings.TrimSpace(strings.Trim(p, `"`))
				if col, ok := t.Cols[cn]; ok {
					col.PK = true
				}
				t.PKList = append(t.PKList, cn)
			}
		}
		// FKs
		reFK := regexp.MustCompile(`(?is)FOREIGN\s+KEY\s*\("([^"]+)"\)\s+REFERENCES\s+"([^"]+)"\s*\("([^"]+)"\)`)
		for _, lm := range reFK.FindAllStringSubmatch(body, -1) {
			fk := FK{Col: lm[1], RefTable: lm[2], RefColumn: lm[3]}
			t.FKs = append(t.FKs, fk)
			if col, ok := t.Cols[fk.Col]; ok {
				col.FK = true
			}
		}
		tables[name] = t
	}
	return tables
}

func splitBody(body string) []string {
	var out []string
	cur := ""
	level := 0
	for _, r := range body {
		if r == '(' {
			level++
		}
		if r == ')' && level > 0 {
			level--
		}
		cur += string(r)
		if r == ',' && level == 0 {
			out = append(out, strings.TrimSpace(cur[:len(cur)-1]))
			cur = ""
		}
	}
	if strings.TrimSpace(cur) != "" {
		out = append(out, strings.TrimSpace(cur))
	}
	return out
}

func toMermaid(tables map[string]*Table) string {
	var b strings.Builder
	b.WriteString("erDiagram\n")
	// relationships
	type edge struct{ from, to string }
	edges := map[edge]bool{}
	for _, t := range tables {
		for _, fk := range t.FKs {
			e := edge{from: fk.RefTable, to: t.Name}
			edges[e] = true
		}
	}
	// stable order
	var es []edge
	for e := range edges {
		es = append(es, e)
	}
	sort.Slice(es, func(i, j int) bool {
		if es[i].from == es[j].from {
			return es[i].to < es[j].to
		}
		return es[i].from < es[j].from
	})
	for _, e := range es {
		fmt.Fprintf(&b, "    %s ||--o{ %s : ref\n", e.from, e.to)
	}
	// tables
	names := make([]string, 0, len(tables))
	for n := range tables {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		t := tables[name]
		fmt.Fprintf(&b, "\n    %s {\n", t.Name)
		// columns
		cols := make([]*Column, 0, len(t.Cols))
		for _, c := range t.Cols {
					cols = append(cols, c)
		}
		sort.Slice(cols, func(i, j int) bool { return cols[i].Name < cols[j].Name })
		for _, c := range cols {
			flags := ""
			if c.PK {
				flags += " PK"
			}
			if c.FK {
				if flags == "" {
					flags = " FK"
				} else {
					flags += " FK"
				}
			}
			fmt.Fprintf(&b, "      %s %s%s\n", c.Type, c.Name, flags)
		}
		b.WriteString("    }\n")
	}
	return b.String()
}

func main() {
	if len(os.Args) < 3 {
		os.Exit(2)
	}
	sqlPath := os.Args[1]
	outPath := os.Args[2]
	data, err := os.ReadFile(sqlPath)
	if err != nil {
		panic(err)
	}
	tables := parse(string(data))
	mmd := toMermaid(tables)
	err = os.WriteFile(outPath, []byte(mmd), 0644)
	if err != nil {
		panic(err)
	}
}
