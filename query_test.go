package kansoql

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/ory/dockertest/v3"
	"github.com/pkg/errors"
)

// TODO: schema
// TODO: advanced bools e.g. !a OR a
// TODO: functions like lower/trim
// TODO: compare vs fields/expr eg a < b - c
// TODO: between
// TODO: dates
// TODO: Not empty
// TODO: handle: IsValid bool   `json:"IsValid" select:"valid"`
// TODO: better handling of values
// TODO: better handling of errors
func TestParse(t *testing.T) {
	ctx := t.Context()
	db, cleanup, err := withDB(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
	}()

	in := "a = ['foo', 'bar', 'acme'] AND owner = :current_user"

	type Row struct {
		A string `json:"name" select:"a"`
		B string `json:"alias" select:"b"`
		V int    `json:"value" select:"COALESCE(c, -1)"`
		O bool   `json:"is_valid" select:"valid"`
		U string `json:"owner" select:"owner"`
	}

	qb := pgq.Select().From("t").Where("1 = ?", 1)

	result := Collect[Row](db, qb).
		WithValues(map[string]any{"current_user": "demo_foo"}).
		WithFilter(in).
		Paged(ctx, 0, 10)

	if result.Err() != nil {
		t.Error(result.Err())
	}
	jss, err := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(jss))
}

func withDB(ctx context.Context) (*pgxpool.Pool, func() error, error) {
	pool, err := dockertest.NewPool("")
	if err != nil {
		return nil, func() error {
			return nil
		}, errors.Errorf("Could not connect to docker: %s", err)
	}

	resource, err := pool.Run("postgres", "latest", []string{"POSTGRES_PASSWORD=admin", "POSTGRES_DB=test"})
	if err != nil {
		return nil, func() error {
			return nil
		}, errors.Errorf("Could not start resource: %s", err)
	}
	_ = resource.Expire(360) // Tell docker to hard kill the container in 60 seconds
	var conn *pgxpool.Pool
	if err := pool.Retry(func() error {
		var err error
		conn, err = pgxpool.New(ctx, (&url.URL{
			Scheme:   "postgres",
			User:     url.UserPassword("postgres", "admin"),
			Host:     fmt.Sprintf("localhost:%s", resource.GetPort("5432/tcp")),
			Path:     "test",
			RawQuery: "sslmode=disable&timezone=UTC",
		}).String())
		if err != nil {
			return errors.WithStack(err)
		}
		return conn.Ping(ctx)
	}); err != nil {
		return nil, func() error {
			return nil
		}, errors.Errorf("Could not connect to docker: %s", err)
	}

	_, err = conn.Exec(ctx, `
CREATE TABLE t (
    a text,
    b text, 
    c int, 
    d int, 
    valid boolean default true, 
    owner text default 'demo'
)`)
	if err != nil {
		return nil, func() error {
			return nil
		}, errors.Errorf("Could not create table: %s", err)
	}

	_, err = conn.Exec(ctx, `INSERT INTO t (a, b, c) VALUES ('foo', 'bar', 1), ('foo', 'baz', 2), ('acme', 'qux', 3)`)
	if err != nil {
		return nil, func() error {
			return nil
		}, errors.Errorf("Could not insert data: %s", err)
	}

	return conn, func() error {
		if err := pool.Purge(resource); err != nil {
			return errors.Errorf("Could not purge resource: %s", err)
		}
		return nil
	}, nil
}
