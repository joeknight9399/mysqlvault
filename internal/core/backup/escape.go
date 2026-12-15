package backup

import (
	"bytes"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

const DefaultMaxPacketBytes = 4 * 1024 * 1024 // 4 MiB

func QuoteIdent(ident string) string {
	return "`" + strings.ReplaceAll(ident, "`", "``") + "`"
}

func FormatSQLValue(raw sql.RawBytes, dbTypeName string) string {
	if raw == nil {
		return "NULL"
	}

	upperType := strings.ToUpper(dbTypeName)

	// Binary, BLOB, BIT, and spatial columns export cleanly as hex literals.
	if isBinaryType(upperType) {
		if len(raw) == 0 {
			return "''"
		}
		return "0x" + hex.EncodeToString(raw)
	}

	// Numeric columns remain unquoted unless empty.
	if isNumericType(upperType) && len(raw) > 0 {
		return string(raw)
	}

	return escapeSQLString(raw)
}

func FormatMaskedSQLValue(raw sql.RawBytes, dbTypeName string, rule *domain.CompiledMaskRule) string {
	if rule == nil {
		return FormatSQLValue(raw, dbTypeName)
	}
	if raw == nil {
		return "NULL"
	}
	masked, isNull := rule.Apply(raw)
	if isNull || masked == nil {
		return "NULL"
	}
	upperType := strings.ToUpper(dbTypeName)
	if isNumericType(upperType) && isNumericLiteral(masked) {
		return string(masked)
	}
	return escapeSQLString(masked)
}

func isNumericLiteral(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for i, c := range b {
		if (c >= '0' && c <= '9') || c == '.' || (i == 0 && (c == '-' || c == '+')) {
			continue
		}
		return false
	}
	return true
}

func isBinaryType(t string) bool {
	return strings.Contains(t, "BLOB") ||
		strings.Contains(t, "BINARY") ||
		strings.Contains(t, "GEOMETRY") ||
		strings.Contains(t, "POINT") ||
		strings.Contains(t, "LINESTRING") ||
		strings.Contains(t, "POLYGON") ||
		t == "BIT"
}

func isNumericType(t string) bool {
	switch t {
	case "TINYINT", "SMALLINT", "MEDIUMINT", "INT", "INTEGER", "BIGINT",
		"UNSIGNED TINYINT", "UNSIGNED SMALLINT", "UNSIGNED MEDIUMINT",
		"UNSIGNED INT", "UNSIGNED BIGINT",
		"FLOAT", "DOUBLE", "DECIMAL", "NUMERIC", "YEAR":
		return true
	default:
		return strings.HasPrefix(t, "INT") ||
			strings.HasPrefix(t, "BIGINT") ||
			strings.HasPrefix(t, "DECIMAL") ||
			strings.HasPrefix(t, "FLOAT") ||
			strings.HasPrefix(t, "DOUBLE")
	}
}

func escapeSQLString(b []byte) string {
	var buf bytes.Buffer
	buf.Grow(len(b) + 2)
	buf.WriteByte('\'')

	for _, c := range b {
		switch c {
		case 0:
			buf.WriteString(`\0`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\\':
			buf.WriteString(`\\`)
		case '\'':
			buf.WriteString(`\'`)
		case '"':
			buf.WriteString(`\"`)
		case 0x1a:
			buf.WriteString(`\Z`)
		default:
			buf.WriteByte(c)
		}
	}

	buf.WriteByte('\'')
	return buf.String()
}

type InsertBatcher struct {
	w         io.Writer
	prefix    string
	maxBytes  int
	buf       bytes.Buffer
	rowCount  int
	totalRows int64
}

func NewInsertBatcher(w io.Writer, tableName string, maxBytes int) *InsertBatcher {
	return NewInsertBatcherWithColumns(w, tableName, nil, maxBytes)
}

func NewInsertBatcherWithColumns(w io.Writer, tableName string, columns []string, maxBytes int) *InsertBatcher {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxPacketBytes
	}
	prefix := fmt.Sprintf("INSERT INTO %s VALUES ", QuoteIdent(tableName))
	if len(columns) > 0 {
		quoted := make([]string, len(columns))
		for i, c := range columns {
			quoted[i] = QuoteIdent(c)
		}
		prefix = fmt.Sprintf("INSERT INTO %s (%s) VALUES ", QuoteIdent(tableName), strings.Join(quoted, ","))
	}
	return &InsertBatcher{
		w:        w,
		prefix:   prefix,
		maxBytes: maxBytes,
	}
}

func (b *InsertBatcher) AddRow(values []string) error {
	rowTuple := "(" + strings.Join(values, ",") + ")"

	if b.rowCount > 0 && b.buf.Len()+len(rowTuple)+2 > b.maxBytes {
		if err := b.Flush(); err != nil {
			return err
		}
	}

	if b.rowCount == 0 {
		b.buf.WriteString(b.prefix)
	} else {
		b.buf.WriteByte(',')
	}
	b.buf.WriteString(rowTuple)
	b.rowCount++
	b.totalRows++
	return nil
}

func (b *InsertBatcher) Flush() error {
	if b.rowCount == 0 {
		return nil
	}
	b.buf.WriteString(";\n")
	if _, err := b.w.Write(b.buf.Bytes()); err != nil {
		return err
	}
	b.buf.Reset()
	b.rowCount = 0
	return nil
}
