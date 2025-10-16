package kansoql

import (
	"fmt"
)

type ctxx struct {
	FieldMap map[string]string
	Values   map[string]any
}

func (e *Expression) sql(c ctxx) (string, []any, error) {
	if e.Op != "" {
		leftSQL, leftValues, err := e.Left.sql(c)
		if err != nil {
			return "", nil, err
		}
		rightSQL, rightValues, err := e.Right.sql(c)
		if err != nil {
			return "", nil, err
		}

		sql := fmt.Sprintf("%s %s %s", leftSQL, e.Op, rightSQL)
		values := append(leftValues, rightValues...)
		return sql, values, nil
	}
	return e.Left.sql(c)
}

func (t *Term) sql(c ctxx) (string, []any, error) {
	sql, values, err := t.Factor.sql(c)
	if err != nil {
		return "", nil, err
	}
	if t.Not {
		return fmt.Sprintf("NOT %s", sql), values, nil
	}
	return sql, values, nil
}

func (f *Factor) sql(c ctxx) (string, []any, error) {
	if f.SubExpr != nil {
		sql, values, err := f.SubExpr.sql(c)
		if err != nil {
			return "", nil, err
		}
		return fmt.Sprintf("(%s)", sql), values, nil
	}
	return f.Cond.sql(c)
}

func (c *Condition) sql(cc ctxx) (string, []any, error) {
	ss, pp, err := c.Value.sql(cc)
	if err != nil {
		return "", nil, err
	}

	field := c.Field
	if sel, ok := cc.FieldMap[c.Field]; ok {
		field = sel
	}

	op := c.Op
	switch c.Op {
	case "~":
		op = "ILIKE"
	case "!~":
		op = "NOT ILIKE"
	case "~~":
		op = "LIKE"
	case "!~~":
		op = "NOT LIKE"
	}
	if c.Value.Array != nil {
		switch op {
		case "=":
			op = "= ANY"
		case "!=":
			op = "NOT = ANY"
		case "<":
			op = "< ALL"
		case ">":
			op = "> ALL"
		case "<=":
			op = "<= ALL"
		case ">=":
			op = ">= ALL"
		}

		sql := fmt.Sprintf("%s %s(%s)", field, op, ss)
		return sql, pp, nil
	}

	sql := fmt.Sprintf("%s %s %s", field, op, ss)
	return sql, pp, nil
}

func (v *Value) sql(c ctxx) (string, []any, error) {
	if v.Boolean != nil {
		return "?", []any{*v.Boolean}, nil
	}
	if v.String != nil {
		return "?", []any{*v.String}, nil
	}
	if v.Number != nil {
		return "?", []any{*v.Number}, nil
	}
	if v.Variable != nil {
		// remove the colon
		key := (*v.Variable)[1:]
		val, ok := c.Values[key]
		if !ok {
			fmt.Println(c.Values)
			return "", nil, fmt.Errorf("missing variable %s", key)
		}

		return "?", []any{val}, nil
	}
	if v.Array != nil {
		list := make([]any, 0)
		for i, s := range *v.Array {
			if i == 0 || i == len(*v.Array)-1 {
				continue
			}
			if i%2 == 0 {
				continue
			}
			list = append(list, s)
		}
		return fmt.Sprintf("?"), []any{list}, nil
	}
	return "", nil, fmt.Errorf("unsupported value type")
}
