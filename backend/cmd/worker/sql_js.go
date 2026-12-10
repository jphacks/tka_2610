//go:build js && wasm

package main

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"syscall/js"
	"time"
)

// durableDB binds database/sql to the synchronous SQLite cursor of this house.
type durableDB struct{ host js.Value }

func (d durableDB) Connect(context.Context) (driver.Conn, error) { return d, nil }
func (d durableDB) Driver() driver.Driver                        { return d }
func (d durableDB) Open(string) (driver.Conn, error)             { return d, nil }
func (d durableDB) Close() error                                 { return nil }
func (d durableDB) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("prepared statements unavailable")
}
func (d durableDB) Begin() (driver.Tx, error) { return nil, errors.New("use storage.transactionSync") }

var positional = regexp.MustCompile(`\$([0-9]+)`)

func (d durableDB) query(ctx context.Context, stmt string, args []driver.NamedValue) (result js.Value, err error) {
	if e := ctx.Err(); e != nil {
		return js.Undefined(), e
	}
	defer recoverJS(&err)
	params := make([]any, len(args))
	for i, p := range args {
		switch v := p.Value.(type) {
		case []byte:
			params[i] = jsBytes(v)
		case time.Time:
			params[i] = v.UTC().Format(time.RFC3339Nano)
		case bool:
			if v {
				params[i] = 1
			} else {
				params[i] = 0
			}
		default:
			params[i] = p.Value
		}
	}
	return d.host.Call("query", positional.ReplaceAllString(stmt, "?${1}"), params), nil
}
func (d durableDB) QueryContext(ctx context.Context, s string, args []driver.NamedValue) (driver.Rows, error) {
	c, e := d.query(ctx, s, args)
	if e != nil {
		return nil, e
	}
	cols := c.Get("columns")
	names := make([]string, cols.Length())
	for i := range names {
		names[i] = cols.Index(i).String()
	}
	return &durableRows{names, c.Get("rows")}, nil
}
func (d durableDB) ExecContext(ctx context.Context, s string, args []driver.NamedValue) (res driver.Result, err error) {
	defer recoverJS(&err)
	c, e := d.query(ctx, s, args)
	if e != nil {
		return nil, e
	}
	rows := c.Get("rows")
	for !rows.Call("next").Get("done").Bool() {
	}
	return driver.RowsAffected(c.Get("cursor").Get("rowsWritten").Int()), nil
}

type durableRows struct {
	columns []string
	iter    js.Value
}

func (r *durableRows) Columns() []string { return r.columns }
func (r *durableRows) Close() error      { r.iter = js.Undefined(); return nil }
func (r *durableRows) Next(dst []driver.Value) (err error) {
	defer recoverJS(&err)
	next := r.iter.Call("next")
	if next.Get("done").Bool() {
		return io.EOF
	}
	row := next.Get("value")
	for i := range dst {
		v := row.Index(i)
		switch v.Type() {
		case js.TypeNull:
			dst[i] = nil
		case js.TypeNumber:
			n := v.Float()
			if n == math.Trunc(n) && math.Abs(n) <= 1<<53 {
				dst[i] = int64(n)
			} else {
				dst[i] = n
			}
		case js.TypeString:
			dst[i] = v.String()
		case js.TypeObject:
			dst[i] = fromBytes(js.Global().Get("Uint8Array").New(v))
		default:
			return fmt.Errorf("unexpected SQLite value %s", v.Type())
		}
	}
	return nil
}

// A thrown exception rolls back transactionSync; preserve the Go error/status for the API caller.
func (d durableDB) atomic(fn func() error) (err error) {
	defer func() {
		if x := recover(); x != nil && err == nil {
			err = fmt.Errorf("SQLite transaction: %v", x)
		}
	}()
	cb := js.FuncOf(func(_ js.Value, _ []js.Value) any {
		if err = fn(); err != nil {
			return err.Error()
		}
		return nil
	})
	defer cb.Release()
	d.host.Call("atomic", cb)
	return err
}
func recoverJS(err *error) {
	if x := recover(); x != nil {
		*err = fmt.Errorf("JavaScript: %v", x)
	}
}
