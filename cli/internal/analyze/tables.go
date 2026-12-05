package analyze

import (
	"fmt"
	"regexp"

	"github.com/elaous/cloudgear/cli/internal/analyze/tsfront"
)

// Table is a declared DynamoDB table.
type Table struct {
	Name, File       string
	Line             int
	PartitionKey     string
	PartitionKeyType string
	SortKey          string
	SortKeyType      string
	TTLAttribute     string
	Region           string
	AllowDestroy     bool
}

var (
	tableName      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,254}$`)
	tableAttribute = regexp.MustCompile(`^[^\s.#:\[\]]{1,255}$`)
)

func checkTableAttribute(what, name string) error {
	if !tableAttribute.MatchString(name) {
		return fmt.Errorf("Invalid %s %q; use 1 to 255 characters without spaces or . # : [ ]", what, name)
	}
	return nil
}

func (a *Analyzer) readTableDecls(model *Model, news []*tsfront.Node) error {
	a.tables = map[*tsfront.Node]*Table{}
	for _, expr := range news {
		if !isClassNew(a.P, expr, "@cloudgear/table", "Table") {
			continue
		}
		decl := expr.Parent
		if decl == nil || decl.Type != "variable_declarator" || decl.ChildByField("value") != expr {
			return fmt.Errorf("%s: assign new Table(...) to a variable so the functions that use it can be traced", a.where(expr))
		}
		at, name, options, err := a.declaration(expr, "Table", "aws", []string{"partitionKey", "partitionKeyType", "sortKey", "sortKeyType", "ttlAttribute", "region", "allowDestroy", "driver"})
		if err != nil {
			return err
		}
		if options == nil {
			return fmt.Errorf("%s: a Table needs options with a partitionKey", at)
		}
		where := at + ": Table options"
		t := &Table{Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}
		var present bool
		if t.PartitionKey, present, err = a.readStringOption(options, "partitionKey", where); err != nil {
			return err
		}
		if !present {
			return fmt.Errorf("%s: a Table needs a partitionKey", at)
		}
		var hasPartitionType, hasSort, hasSortType, hasTTL bool
		if t.PartitionKeyType, hasPartitionType, err = a.readStringOption(options, "partitionKeyType", where); err != nil {
			return err
		}
		if t.SortKey, hasSort, err = a.readStringOption(options, "sortKey", where); err != nil {
			return err
		}
		if t.SortKeyType, hasSortType, err = a.readStringOption(options, "sortKeyType", where); err != nil {
			return err
		}
		if t.TTLAttribute, hasTTL, err = a.readStringOption(options, "ttlAttribute", where); err != nil {
			return err
		}
		if t.Region, _, err = a.readRegion(options, at+": Table", "aws"); err != nil {
			return err
		}
		if t.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where); err != nil {
			return err
		}
		if !tableName.MatchString(name) {
			return wrapAt(at, fmt.Errorf(`Invalid table name "%s"; start with a letter and use up to 255 letters, digits, "_" or "-"`, name))
		}
		if err := checkTableAttribute("partition key", t.PartitionKey); err != nil {
			return wrapAt(at, err)
		}
		if hasSort {
			if err := checkTableAttribute("sort key", t.SortKey); err != nil {
				return wrapAt(at, err)
			}
			if t.SortKey == t.PartitionKey {
				return wrapAt(at, fmt.Errorf(`The sort key "%s" is the partition key`, t.SortKey))
			}
		} else if hasSortType {
			return wrapAt(at, fmt.Errorf("sortKeyType needs a sortKey"))
		}
		for i, kind := range []string{t.PartitionKeyType, t.SortKeyType} {
			if (i == 0 && hasPartitionType || i == 1 && hasSortType) && kind != "string" && kind != "number" && kind != "binary" {
				return wrapAt(at, fmt.Errorf(`Unsupported key type "%s" (supported: string, number, binary)`, kind))
			}
		}
		if hasTTL {
			if err := checkTableAttribute("ttl attribute", t.TTLAttribute); err != nil {
				return wrapAt(at, err)
			}
			if t.TTLAttribute == t.PartitionKey || t.TTLAttribute == t.SortKey {
				return wrapAt(at, fmt.Errorf(`The ttl attribute "%s" is a key`, t.TTLAttribute))
			}
		}
		for _, other := range model.Tables {
			if other.Name == name {
				return fmt.Errorf(`%s: Table "%s" is also declared at %s:%d; declare each table once`, at, name, other.File, other.Line)
			}
		}
		a.tables[decl] = t
		model.Tables = append(model.Tables, t)
	}
	return nil
}
