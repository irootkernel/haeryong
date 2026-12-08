package sqlmock

import (
	"database/sql/driver"
	"io"
)

// Rows defines a canned result set returned by ExpectedQuery.WillReturnRows.
type Rows struct {
	cols      []string
	rows      [][]driver.Value
	rowErrors map[int]error
	closeErr  error
}

// NewRows initializes a Rows builder with the given column names.
func NewRows(columns ...string) *Rows {
	return &Rows{
		cols: append([]string(nil), columns...),
	}
}

// AddRow appends a row of values. Standard Go numeric/string/byte/time values
// are automatically normalized to driver.Value.
func (r *Rows) AddRow(values ...any) *Rows {
	row := make([]driver.Value, len(values))
	for i, v := range values {
		cv, err := convertToDriverValue(v)
		if err != nil {
			row[i] = v
			continue
		}
		row[i] = cv
	}
	r.rows = append(r.rows, row)
	return r
}

// RowError configures an error to be returned when advancing to the 0-indexed row.
func (r *Rows) RowError(row int, err error) *Rows {
	if r.rowErrors == nil {
		r.rowErrors = map[int]error{}
	}
	r.rowErrors[row] = err
	return r
}

// CloseError configures an error to be returned when Rows.Close() is called.
func (r *Rows) CloseError(err error) *Rows {
	r.closeErr = err
	return r
}

func (r *Rows) toDriverRows() driver.Rows {
	rowsCopy := make([][]driver.Value, len(r.rows))
	for i, row := range r.rows {
		cp := make([]driver.Value, len(row))
		for j, v := range row {
			if b, ok := v.([]byte); ok {
				bc := make([]byte, len(b))
				copy(bc, b)
				cp[j] = bc
			} else {
				cp[j] = v
			}
		}
		rowsCopy[i] = cp
	}
	var errCopy map[int]error
	if len(r.rowErrors) > 0 {
		errCopy = make(map[int]error, len(r.rowErrors))
		for k, v := range r.rowErrors {
			errCopy[k] = v
		}
	}
	return &mockRows{
		cols:      append([]string(nil), r.cols...),
		rows:      rowsCopy,
		rowErrors: errCopy,
		closeErr:  r.closeErr,
	}
}

type mockRows struct {
	cols      []string
	rows      [][]driver.Value
	rowErrors map[int]error
	closeErr  error
	pos       int
}

func (r *mockRows) Columns() []string { return r.cols }

func (r *mockRows) Close() error { return r.closeErr }

func (r *mockRows) Next(dest []driver.Value) error {
	if err, ok := r.rowErrors[r.pos]; ok && err != nil {
		r.pos++
		return err
	}
	if r.pos >= len(r.rows) {
		return io.EOF
	}
	row := r.rows[r.pos]
	r.pos++
	for i := 0; i < len(dest) && i < len(row); i++ {
		dest[i] = row[i]
	}
	return nil
}
