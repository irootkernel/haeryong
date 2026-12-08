// Package sqlmock provides an offline, zero-external-dependency in-memory
// database/sql/driver mock for unit and integration tests.
package sqlmock

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Argument is a custom matcher for SQL parameter assertions in WithArgs.
type Argument interface {
	Match(driver.Value) bool
}

type anyArg struct{}

func (anyArg) Match(driver.Value) bool { return true }

// AnyArg matches any SQL parameter value.
func AnyArg() Argument { return anyArg{} }

// New creates a new *sql.DB backed by an isolated in-memory mock connector
// (without registering a global driver) and returns the database handle
// alongside its expectation controller.
func New() (*sql.DB, *Mock, error) {
	m := &Mock{
		ordered: true,
	}
	drv := &mockDriver{mock: m}
	db := sql.OpenDB(&mockConnector{driver: drv})
	return db, m, nil
}

// Mock records and verifies SQL expectations in a race-safe manner.
type Mock struct {
	mu           sync.Mutex
	ordered      bool
	expectations []expectation
}

// MatchExpectationsInOrder controls whether expectations must be matched in the
// exact order they were registered (default true).
func (m *Mock) MatchExpectationsInOrder(inOrder bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ordered = inOrder
}

// ExpectBegin registers an expected transaction begin.
func (m *Mock) ExpectBegin() *ExpectedBegin {
	e := &ExpectedBegin{}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectCommit registers an expected transaction commit.
func (m *Mock) ExpectCommit() *ExpectedCommit {
	e := &ExpectedCommit{}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectRollback registers an expected transaction rollback.
func (m *Mock) ExpectRollback() *ExpectedRollback {
	e := &ExpectedRollback{}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectExec registers an expected Exec/ExecContext matching pattern (regular
// expression, falling back to substring match if pattern is not valid regex).
func (m *Mock) ExpectExec(pattern string) *ExpectedExec {
	e := &ExpectedExec{pattern: compilePattern(pattern)}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectQuery registers an expected Query/QueryContext/QueryRowContext matching
// pattern (regular expression, falling back to substring match if invalid regex).
func (m *Mock) ExpectQuery(pattern string) *ExpectedQuery {
	e := &ExpectedQuery{pattern: compilePattern(pattern)}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectPrepare registers an expected Prepare/PrepareContext matching pattern.
func (m *Mock) ExpectPrepare(pattern string) *ExpectedPrepare {
	e := &ExpectedPrepare{pattern: compilePattern(pattern)}
	m.mu.Lock()
	m.expectations = append(m.expectations, e)
	m.mu.Unlock()
	return e
}

// ExpectationsWereMet returns an error if any registered expectation was not
// triggered (including child expectations or expected statement closes).
func (m *Mock) ExpectationsWereMet() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var unmet []string
	for _, exp := range m.expectations {
		if !exp.triggered() {
			unmet = append(unmet, exp.describe())
			continue
		}
		if prep, ok := exp.(*ExpectedPrepare); ok {
			if prep.expectClose && !prep.closed {
				unmet = append(unmet, fmt.Sprintf("Prepare(%q) expected Close()", prep.pattern.raw))
			}
			for _, child := range prep.children {
				if !child.triggered() {
					unmet = append(unmet, fmt.Sprintf("Prepare(%q) -> %s", prep.pattern.raw, child.describe()))
				}
			}
		}
	}
	if len(unmet) > 0 {
		return fmt.Errorf("sqlmock: unmet expectations: %s", strings.Join(unmet, "; "))
	}
	return nil
}

type sqlPattern struct {
	raw string
	re  *regexp.Regexp
}

func compilePattern(pattern string) sqlPattern {
	if pattern == "" {
		return sqlPattern{}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return sqlPattern{raw: pattern}
	}
	return sqlPattern{raw: pattern, re: re}
}

func (p sqlPattern) match(query string) bool {
	if p.raw == "" {
		return true
	}
	if p.re != nil {
		if p.re.MatchString(query) {
			return true
		}
		return p.re.MatchString(normalizeSQL(query))
	}
	return strings.Contains(query, p.raw) || strings.Contains(normalizeSQL(query), normalizeSQL(p.raw))
}

func normalizeSQL(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

type expectation interface {
	triggered() bool
	markTriggered()
	describe() string
}

type baseExpectation struct {
	met bool
	err error
}

func (b *baseExpectation) triggered() bool { return b.met }
func (b *baseExpectation) markTriggered()  { b.met = true }

// ExpectedBegin configures a mocked transaction Begin/BeginTx call.
type ExpectedBegin struct {
	baseExpectation
}

// WillReturnError makes Begin/BeginTx return err.
func (e *ExpectedBegin) WillReturnError(err error) *ExpectedBegin {
	e.err = err
	return e
}

func (e *ExpectedBegin) describe() string { return "Begin()" }

// ExpectedCommit configures a mocked transaction Commit call.
type ExpectedCommit struct {
	baseExpectation
}

// WillReturnError makes Commit return err.
func (e *ExpectedCommit) WillReturnError(err error) *ExpectedCommit {
	e.err = err
	return e
}

func (e *ExpectedCommit) describe() string { return "Commit()" }

// ExpectedRollback configures a mocked transaction Rollback call.
type ExpectedRollback struct {
	baseExpectation
}

// WillReturnError makes Rollback return err.
func (e *ExpectedRollback) WillReturnError(err error) *ExpectedRollback {
	e.err = err
	return e
}

func (e *ExpectedRollback) describe() string { return "Rollback()" }

// ExpectedExec configures a mocked Exec/ExecContext call.
type ExpectedExec struct {
	baseExpectation
	pattern      sqlPattern
	hasArgs      bool
	args         []any
	lastInsertID int64
	rowsAffected int64
	hasResult    bool
}

// WithArgs asserts the exact SQL parameter list passed to Exec/ExecContext.
func (e *ExpectedExec) WithArgs(args ...any) *ExpectedExec {
	e.hasArgs = true
	e.args = append([]any(nil), args...)
	return e
}

// WillReturnResult sets the sql.Result returned by Exec/ExecContext.
func (e *ExpectedExec) WillReturnResult(lastInsertID, rowsAffected int64) *ExpectedExec {
	e.lastInsertID = lastInsertID
	e.rowsAffected = rowsAffected
	e.hasResult = true
	return e
}

// WillReturnError makes Exec/ExecContext return err.
func (e *ExpectedExec) WillReturnError(err error) *ExpectedExec {
	e.err = err
	return e
}

func (e *ExpectedExec) describe() string {
	return fmt.Sprintf("Exec(%q)", e.pattern.raw)
}

// ExpectedQuery configures a mocked Query/QueryContext/QueryRowContext call.
type ExpectedQuery struct {
	baseExpectation
	pattern sqlPattern
	hasArgs bool
	args    []any
	rows    *Rows
}

// WithArgs asserts the exact SQL parameter list passed to Query/QueryContext.
func (e *ExpectedQuery) WithArgs(args ...any) *ExpectedQuery {
	e.hasArgs = true
	e.args = append([]any(nil), args...)
	return e
}

// WillReturnRows sets the Rows returned by Query/QueryContext.
func (e *ExpectedQuery) WillReturnRows(rows *Rows) *ExpectedQuery {
	e.rows = rows
	return e
}

// WillReturnError makes Query/QueryContext return err.
func (e *ExpectedQuery) WillReturnError(err error) *ExpectedQuery {
	e.err = err
	return e
}

func (e *ExpectedQuery) describe() string {
	return fmt.Sprintf("Query(%q)", e.pattern.raw)
}

// ExpectedPrepare configures a mocked Prepare/PrepareContext call and optional
// statement-scoped Exec/Query expectations.
type ExpectedPrepare struct {
	baseExpectation
	pattern     sqlPattern
	expectClose bool
	closed      bool
	children    []expectation
}

// WillReturnError makes Prepare/PrepareContext return err.
func (e *ExpectedPrepare) WillReturnError(err error) *ExpectedPrepare {
	e.err = err
	return e
}

// WillBeClosed asserts that Close() is called on the prepared statement.
func (e *ExpectedPrepare) WillBeClosed() *ExpectedPrepare {
	e.expectClose = true
	return e
}

// ExpectExec registers an Exec expectation scoped to this prepared statement.
func (e *ExpectedPrepare) ExpectExec() *ExpectedExec {
	child := &ExpectedExec{pattern: e.pattern}
	e.children = append(e.children, child)
	return child
}

// ExpectQuery registers a Query expectation scoped to this prepared statement.
func (e *ExpectedPrepare) ExpectQuery() *ExpectedQuery {
	child := &ExpectedQuery{pattern: e.pattern}
	e.children = append(e.children, child)
	return child
}

func (e *ExpectedPrepare) describe() string {
	return fmt.Sprintf("Prepare(%q)", e.pattern.raw)
}

type mockResult struct {
	lastInsertID int64
	rowsAffected int64
}

func (r mockResult) LastInsertId() (int64, error) { return r.lastInsertID, nil }
func (r mockResult) RowsAffected() (int64, error) { return r.rowsAffected, nil }

type mockDriver struct {
	mock *Mock
}

func (d *mockDriver) Open(string) (driver.Conn, error) {
	return &mockConn{mock: d.mock}, nil
}

func (d *mockDriver) OpenConnector(string) (driver.Connector, error) {
	return &mockConnector{driver: d}, nil
}

type mockConnector struct {
	driver *mockDriver
}

func (c *mockConnector) Connect(ctx context.Context) (driver.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &mockConn{mock: c.driver.mock}, nil
}

func (c *mockConnector) Driver() driver.Driver { return c.driver }

type mockConn struct {
	mock *Mock
}

func (c *mockConn) Ping(ctx context.Context) error {
	return ctx.Err()
}

func (c *mockConn) ResetSession(ctx context.Context) error {
	return ctx.Err()
}

func (c *mockConn) IsValid() bool { return true }

func (c *mockConn) Close() error { return nil }

func (c *mockConn) CheckNamedValue(nv *driver.NamedValue) error {
	converted, err := convertToDriverValue(nv.Value)
	if err != nil {
		return err
	}
	nv.Value = converted
	return nil
}

func (c *mockConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *mockConn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	exp, err := c.mock.matchExpectation("Begin()", func(e expectation) (bool, error) {
		_, ok := e.(*ExpectedBegin)
		return ok, nil
	})
	if err != nil {
		return nil, err
	}
	eb := exp.(*ExpectedBegin)
	if eb.err != nil {
		return nil, eb.err
	}
	return &mockTx{mock: c.mock}, nil
}

func (c *mockConn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *mockConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	exp, err := c.mock.matchExpectation(fmt.Sprintf("Prepare(%q)", query), func(e expectation) (bool, error) {
		ep, ok := e.(*ExpectedPrepare)
		if !ok {
			return false, nil
		}
		if !ep.pattern.match(query) {
			return false, fmt.Errorf("sqlmock: Prepare query %q did not match expected pattern %q", query, ep.pattern.raw)
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	ep := exp.(*ExpectedPrepare)
	if ep.err != nil {
		return nil, ep.err
	}
	return &mockStmt{mock: c.mock, prep: ep, query: query}, nil
}

func (c *mockConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.mock.exec(nil, query, args)
}

func (c *mockConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.mock.query(nil, query, args)
}

type mockTx struct {
	mock *Mock
}

func (t *mockTx) Commit() error {
	exp, err := t.mock.matchExpectation("Commit()", func(e expectation) (bool, error) {
		_, ok := e.(*ExpectedCommit)
		return ok, nil
	})
	if err != nil {
		return err
	}
	return exp.(*ExpectedCommit).err
}

func (t *mockTx) Rollback() error {
	exp, err := t.mock.matchExpectation("Rollback()", func(e expectation) (bool, error) {
		_, ok := e.(*ExpectedRollback)
		return ok, nil
	})
	if err != nil {
		return err
	}
	return exp.(*ExpectedRollback).err
}

type mockStmt struct {
	mock  *Mock
	prep  *ExpectedPrepare
	query string
}

func (s *mockStmt) Close() error {
	s.mock.mu.Lock()
	s.prep.closed = true
	s.mock.mu.Unlock()
	return nil
}

func (s *mockStmt) NumInput() int { return -1 }

func (s *mockStmt) CheckNamedValue(nv *driver.NamedValue) error {
	converted, err := convertToDriverValue(nv.Value)
	if err != nil {
		return err
	}
	nv.Value = converted
	return nil
}

func (s *mockStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.ExecContext(context.Background(), valuesToNamed(args))
}

func (s *mockStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.mock.exec(s.prep, s.query, args)
}

func (s *mockStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.QueryContext(context.Background(), valuesToNamed(args))
}

func (s *mockStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.mock.query(s.prep, s.query, args)
}

func valuesToNamed(vals []driver.Value) []driver.NamedValue {
	out := make([]driver.NamedValue, len(vals))
	for i, v := range vals {
		out[i] = driver.NamedValue{Ordinal: i + 1, Value: v}
	}
	return out
}

func (m *Mock) exec(prep *ExpectedPrepare, query string, args []driver.NamedValue) (driver.Result, error) {
	matcher := func(e expectation) (bool, error) {
		ee, ok := e.(*ExpectedExec)
		if !ok {
			return false, nil
		}
		if !ee.pattern.match(query) {
			return false, fmt.Errorf("sqlmock: Exec query %q did not match expected pattern %q", query, ee.pattern.raw)
		}
		if ee.hasArgs {
			if err := matchArgs(ee.args, args); err != nil {
				return false, fmt.Errorf("sqlmock: Exec(%q): %w", query, err)
			}
		}
		return true, nil
	}
	var (
		exp expectation
		err error
	)
	if prep != nil && len(prep.children) > 0 {
		exp, err = m.matchFromSlice(prep.children, fmt.Sprintf("Stmt.Exec(%q)", query), matcher)
	} else {
		exp, err = m.matchExpectation(fmt.Sprintf("Exec(%q)", query), matcher)
	}
	if err != nil {
		return nil, err
	}
	ee := exp.(*ExpectedExec)
	if ee.err != nil {
		return nil, ee.err
	}
	return mockResult{lastInsertID: ee.lastInsertID, rowsAffected: ee.rowsAffected}, nil
}

func (m *Mock) query(prep *ExpectedPrepare, query string, args []driver.NamedValue) (driver.Rows, error) {
	matcher := func(e expectation) (bool, error) {
		eq, ok := e.(*ExpectedQuery)
		if !ok {
			return false, nil
		}
		if !eq.pattern.match(query) {
			return false, fmt.Errorf("sqlmock: Query %q did not match expected pattern %q", query, eq.pattern.raw)
		}
		if eq.hasArgs {
			if err := matchArgs(eq.args, args); err != nil {
				return false, fmt.Errorf("sqlmock: Query(%q): %w", query, err)
			}
		}
		return true, nil
	}
	var (
		exp expectation
		err error
	)
	if prep != nil && len(prep.children) > 0 {
		exp, err = m.matchFromSlice(prep.children, fmt.Sprintf("Stmt.Query(%q)", query), matcher)
	} else {
		exp, err = m.matchExpectation(fmt.Sprintf("Query(%q)", query), matcher)
	}
	if err != nil {
		return nil, err
	}
	eq := exp.(*ExpectedQuery)
	if eq.err != nil {
		return nil, eq.err
	}
	if eq.rows == nil {
		return NewRows().toDriverRows(), nil
	}
	return eq.rows.toDriverRows(), nil
}

func (m *Mock) matchExpectation(callDesc string, check func(expectation) (bool, error)) (expectation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.matchLocked(m.expectations, callDesc, check)
}

func (m *Mock) matchFromSlice(list []expectation, callDesc string, check func(expectation) (bool, error)) (expectation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.matchLocked(list, callDesc, check)
}

func (m *Mock) matchLocked(list []expectation, callDesc string, check func(expectation) (bool, error)) (expectation, error) {
	var firstErr error
	for _, exp := range list {
		if exp.triggered() {
			continue
		}
		matched, err := check(exp)
		if matched {
			exp.markTriggered()
			return exp, nil
		}
		if m.ordered {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("sqlmock: unexpected call %s; next expected %s", callDesc, exp.describe())
		}
		if firstErr == nil && err != nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, fmt.Errorf("sqlmock: unexpected call %s; all expectations already met or none matched", callDesc)
}

func matchArgs(expected []any, actual []driver.NamedValue) error {
	if len(expected) != len(actual) {
		return fmt.Errorf("expected %d args, got %d", len(expected), len(actual))
	}
	for i, want := range expected {
		got := actual[i].Value
		if matcher, ok := want.(Argument); ok {
			if !matcher.Match(got) {
				return fmt.Errorf("arg %d (%v) did not satisfy matcher", i, got)
			}
			continue
		}
		wantVal, err := convertToDriverValue(want)
		if err != nil {
			return fmt.Errorf("arg %d: invalid expected value %v: %w", i, want, err)
		}
		if !driverValuesEqual(wantVal, got) {
			return fmt.Errorf("arg %d mismatch: expected %#v (%T), got %#v (%T)", i, wantVal, wantVal, got, got)
		}
	}
	return nil
}

func convertToDriverValue(v any) (driver.Value, error) {
	if v == nil {
		return nil, nil
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return nil, nil
	}
	return driver.DefaultParameterConverter.ConvertValue(v)
}

func driverValuesEqual(a, b driver.Value) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if ab, ok := a.([]byte); ok {
		bb, ok := b.([]byte)
		return ok && bytes.Equal(ab, bb)
	}
	if at, ok := a.(time.Time); ok {
		bt, ok := b.(time.Time)
		return ok && at.Equal(bt)
	}
	return reflect.DeepEqual(a, b)
}
