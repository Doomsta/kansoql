package kansoql

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pkg/errors"
	"reflect"
	"strings"
	"time"
)

type CollectResult[T any] struct {
	err  error
	list []T

	took   time.Duration
	query  string
	params []any
}

func (r CollectResult[T]) Unwrap() []T {
	if r.err != nil {
		panic(r.err)
	}
	return r.list
}

func (r CollectResult[T]) Err() error {
	return r.err
}

func reflectCols[T any](qb pgq.SelectBuilder) pgq.SelectBuilder {
	var t T
	val := reflect.TypeOf(t)

	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		sel := field.Tag.Get("select")
		if sel == "" {
			continue
		}
		qb = qb.Column(sel)
	}
	return qb
}

func collectRows[T any](ctx context.Context, db *pgxpool.Pool, qb pgq.SelectBuilder) CollectResult[T] {
	qb = reflectCols[T](qb.RemoveColumns())

	start := time.Now()
	s, p, err := qb.SQL()
	took := time.Since(start)
	if err != nil {
		return CollectResult[T]{err: err, query: s, params: p, took: took}
	}
	dest := []T{}
	err = pgxscan.Select(ctx, db, &dest, s, p...)
	return CollectResult[T]{err: err, list: dest, query: s, params: p, took: took}
}

type CollectPagedResult[T any] struct {
	err error

	offset int
	limit  int
	total  int
	list   []T

	query  string
	params []any
	took   time.Duration

	total_query  string
	total_params []any
	total_took   time.Duration
}

func (r CollectPagedResult[T]) Get() ([]T, error) {
	return r.list, r.err
}

func (r CollectPagedResult[T]) Unwrap() []T {
	if r.err != nil {
		panic(r.err)
	}
	return r.list
}

func (r CollectPagedResult[T]) Err() error {
	return r.err
}

func (r CollectPagedResult[T]) MarshalJSON() ([]byte, error) {
	return r.JSON()
}

func (r CollectPagedResult[T]) JSON() ([]byte, error) {
	if r.list == nil {
		r.list = []T{}
	}
	m := map[string]any{
		"total":  r.total,
		"offset": r.offset,
		"limit":  r.limit,
		"list":   r.list,
		"_": map[string]any{
			"list": map[string]any{
				"params": r.params,
				"query":  r.query,
				"took":   r.took.String(),
			},
			"total": map[string]any{
				"params": r.total_params,
				"query":  r.total_query,
				"took":   r.total_took.String(),
			},
		},
	}
	return json.Marshal(m)
}

func collectPagedRows[T any](ctx context.Context, db *pgxpool.Pool, qb pgq.SelectBuilder, offset, limit int) CollectPagedResult[T] {
	result := CollectPagedResult[T]{
		err:    nil,
		offset: offset,
		limit:  limit,
	}

	qb = qb.RemoveColumns()

	startTotal := time.Now()
	result.total, result.total_query, result.total_params, result.err = getTotalCount(ctx, db, qb)

	result.total_took = time.Since(startTotal)
	if result.err != nil {
		return result
	}

	var t T
	val := reflect.TypeOf(t)

	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		sel := field.Tag.Get("select")
		if sel == "" {
			continue
		}

		qb = qb.Column(sel + " " + field.Name)
	}
	qb = qb.
		Limit(uint64(limit)). // param?
		Offset(uint64(offset)) // param?

	start := time.Now()
	result.query, result.params, result.err = qb.SQL()
	result.took = time.Since(start)
	if result.err != nil {
		return result
	}
	fmt.Println(result.query)

	result.err = pgxscan.Select(ctx, db, &result.list, result.query, result.params...)
	return result
}

func getTotalCount(ctx context.Context, db *pgxpool.Pool, qb pgq.SelectBuilder) (int, string, []any, error) {
	countQuery := qb.RemoveColumns().Column("COUNT(*) total_count")
	s, p, err := countQuery.SQL()
	if err != nil {
		return 0, "", nil, errors.WithMessage(err, "failed to build count query")
	}

	// TODO find a solution for ORDER BY (PR)
	split := strings.SplitN(s, "ORDER BY", 2)
	s = split[0]

	if db == nil {
		return 0, s, p, errors.New("db cant be nil")
	}

	var totalCount int
	err = db.QueryRow(ctx, s, p...).Scan(&totalCount)
	if err != nil {
		return 0, s, p, errors.WithMessage(err, "failed to execute count query")
	}

	return totalCount, s, p, nil
}

type Collector[T any] struct {
	db *pgxpool.Pool
	qb pgq.SelectBuilder

	filterSQL    string
	filterParams []any
	filterErr    error

	values map[string]any
}

func (c Collector[T]) WithFilter(filter string) Collector[T] {
	expr, err := Parse(filter)
	if err != nil {
		c.filterErr = err
		return c
	}

	cctx := ctxx{
		FieldMap: map[string]string{},
		Values:   c.values,
	}

	var t T
	val := reflect.TypeOf(t)

	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		sel := field.Tag.Get("select")
		if sel == "" {
			continue
		}
		alias := field.Name
		if field.Tag.Get("json") != "" {
			alias = field.Tag.Get("json")
		}
		cctx.FieldMap[alias] = sel
	}

	sql, params, err := expr.sql(cctx)
	if err != nil {
		c.filterErr = err
	}
	c.qb = c.qb.Where("("+sql+")", params...)
	return c
}

func (c Collector[T]) Paged(ctx context.Context, offset, limit int) CollectPagedResult[T] {
	if c.filterErr != nil {
		return CollectPagedResult[T]{err: c.filterErr}
	}
	return collectPagedRows[T](ctx, c.db, c.qb, offset, limit)
}

func (c Collector[T]) Rows(ctx context.Context) CollectResult[T] {
	if c.filterErr != nil {
		return CollectResult[T]{err: c.filterErr}
	}
	return collectRows[T](ctx, c.db, c.qb)
}

func (c Collector[T]) Query(ctx context.Context) ([]T, error) {
	rows := collectRows[T](ctx, c.db, c.qb)
	return rows.list, rows.err
}

// TODO add a way to pass values to the query
func (c Collector[T]) WithValues(m map[string]any) Collector[T] {
	c.values = m
	return c
}

func Collect[T any](db *pgxpool.Pool, qb pgq.SelectBuilder) Collector[T] {
	return Collector[T]{
		db: db,
		qb: qb,
	}
}
