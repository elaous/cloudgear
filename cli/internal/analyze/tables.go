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
		d, err := a.readTableDecl(expr, at, name, options)
		if err != nil {
			return err
		}
		if err := d.validate(); err != nil {
			return err
		}
		t := &d.Table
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

// TableDecl is a Table as written, before it is validated.
type TableDecl struct {
	Table
	At                                             string
	HasPartitionType, HasSort, HasSortType, HasTTL bool
}

func (a *Analyzer) readTableDecl(expr *tsfront.Node, at, name string, options *tsfront.Node) (*TableDecl, error) {
	where := at + ": Table options"
	d := &TableDecl{Table: Table{Name: name, File: a.rel(expr.File.Path), Line: expr.Line()}, At: at}
	var present bool
	var err error
	if d.PartitionKey, present, err = a.readStringOption(options, "partitionKey", where); err != nil {
		return nil, err
	}
	if !present {
		return nil, fmt.Errorf("%s: a Table needs a partitionKey", at)
	}
	if d.PartitionKeyType, d.HasPartitionType, err = a.readStringOption(options, "partitionKeyType", where); err != nil {
		return nil, err
	}
	if d.SortKey, d.HasSort, err = a.readStringOption(options, "sortKey", where); err != nil {
		return nil, err
	}
	if d.SortKeyType, d.HasSortType, err = a.readStringOption(options, "sortKeyType", where); err != nil {
		return nil, err
	}
	if d.TTLAttribute, d.HasTTL, err = a.readStringOption(options, "ttlAttribute", where); err != nil {
		return nil, err
	}
	if d.Region, _, err = a.readRegion(options, at+": Table", "aws"); err != nil {
		return nil, err
	}
	if d.AllowDestroy, _, err = a.readBooleanOption(options, "allowDestroy", where); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *TableDecl) validate() error {
	at := d.At
	if !tableName.MatchString(d.Name) {
		return wrapAt(at, fmt.Errorf(`Invalid table name "%s"; start with a letter and use up to 255 letters, digits, "_" or "-"`, d.Name))
	}
	if err := checkTableAttribute("partition key", d.PartitionKey); err != nil {
		return wrapAt(at, err)
	}
	if d.HasSort {
		if err := checkTableAttribute("sort key", d.SortKey); err != nil {
			return wrapAt(at, err)
		}
		if d.SortKey == d.PartitionKey {
			return wrapAt(at, fmt.Errorf(`The sort key "%s" is the partition key`, d.SortKey))
		}
	} else if d.HasSortType {
		return wrapAt(at, fmt.Errorf("sortKeyType needs a sortKey"))
	}
	for i, kind := range []string{d.PartitionKeyType, d.SortKeyType} {
		if (i == 0 && d.HasPartitionType || i == 1 && d.HasSortType) && kind != "string" && kind != "number" && kind != "binary" {
			return wrapAt(at, fmt.Errorf(`Unsupported key type "%s" (supported: string, number, binary)`, kind))
		}
	}
	if d.HasTTL {
		if err := checkTableAttribute("ttl attribute", d.TTLAttribute); err != nil {
			return wrapAt(at, err)
		}
		if d.TTLAttribute == d.PartitionKey || d.TTLAttribute == d.SortKey {
			return wrapAt(at, fmt.Errorf(`The ttl attribute "%s" is a key`, d.TTLAttribute))
		}
	}
	return nil
}
