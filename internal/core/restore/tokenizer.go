package restore

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

const (
	readBufferSize    = 64 * 1024        // 64 KiB streaming read buffer
	MaxStatementBytes = 64 * 1024 * 1024 // 64 MiB safety ceiling per single SQL statement
)

type parserState int

const (
	stateNormal parserState = iota
	stateSingleQuote
	stateDoubleQuote
	stateBacktick
	stateLineComment
	stateBlockComment
)

// StreamStatements parses an SQL stream incrementally and invokes onStatement for each complete SQL statement.
func StreamStatements(ctx context.Context, r io.Reader, onStatement func(stmt string) error) error {
	br := bufio.NewReaderSize(r, readBufferSize)
	delimiter := ";"
	state := stateNormal
	inExecComment := false

	var stmtBuf bytes.Buffer
	var lineBuf bytes.Buffer
	atLineStart := true
	stmtIndex := 0

	emitCurrent := func() error {
		stmt := strings.TrimSpace(stmtBuf.String())
		stmtBuf.Reset()
		if stmt == "" {
			return nil
		}
		stmtIndex++
		return onStatement(stmt)
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		b, err := br.ReadByte()
		if err != nil {
			if err == io.EOF {
				break
			}
			return fmt.Errorf("read SQL stream: %w", err)
		}

		if stmtBuf.Len() >= MaxStatementBytes {
			return fmt.Errorf("%w: statement #%d exceeded %d bytes", domain.ErrSQLSyntaxExecution, stmtIndex+1, MaxStatementBytes)
		}

		if state == stateNormal && atLineStart && lineBuf.Len() == 0 {
			if isHorizontalSpace(b) {
				stmtBuf.WriteByte(b)
				continue
			}
		}

		switch state {
		case stateNormal:
			if atLineStart {
				lineBuf.WriteByte(b)
				if b == '\n' {
					lineStr := strings.TrimSpace(lineBuf.String())
					lineBuf.Reset()
					if newDelim, ok := parseDelimiterDirective(lineStr); ok {
						if err := emitCurrent(); err != nil {
							return err
						}
						delimiter = newDelim
						atLineStart = true
						continue
					}
					stmtBuf.WriteString(lineStr)
					stmtBuf.WriteByte('\n')
					atLineStart = true
					continue
				}
				if couldBeDelimiterPrefix(lineBuf.Bytes()) {
					continue
				}
				stmtBuf.Write(lineBuf.Bytes())
				lineBuf.Reset()
				atLineStart = false
				stmtBuf.Truncate(stmtBuf.Len() - 1)
			}

			if b == '\n' {
				stmtBuf.WriteByte(b)
				atLineStart = true
				continue
			}

			switch b {
			case '\'':
				state = stateSingleQuote
				stmtBuf.WriteByte(b)
			case '"':
				state = stateDoubleQuote
				stmtBuf.WriteByte(b)
			case '`':
				state = stateBacktick
				stmtBuf.WriteByte(b)
			case '#':
				state = stateLineComment
			case '-':
				peeked, _ := br.Peek(2)
				if len(peeked) >= 1 && peeked[0] == '-' && (len(peeked) == 1 || isWhitespace(peeked[1])) {
					_, _ = br.ReadByte()
					state = stateLineComment
				} else {
					stmtBuf.WriteByte(b)
				}
			case '/':
				peeked, _ := br.Peek(1)
				if len(peeked) == 1 && peeked[0] == '*' {
					_, _ = br.ReadByte()
					execPeek, _ := br.Peek(1)
					if len(execPeek) == 1 && execPeek[0] == '!' {
						stmtBuf.WriteString("/*")
						inExecComment = true
					} else {
						inExecComment = false
					}
					state = stateBlockComment
				} else {
					stmtBuf.WriteByte(b)
				}
			default:
				stmtBuf.WriteByte(b)
				if strings.HasSuffix(stmtBuf.String(), delimiter) {
					trimmed := strings.TrimSuffix(stmtBuf.String(), delimiter)
					stmtBuf.Reset()
					stmtBuf.WriteString(trimmed)
					if err := emitCurrent(); err != nil {
						return err
					}
				}
			}

		case stateSingleQuote:
			stmtBuf.WriteByte(b)
			if b == '\\' {
				if next, err := br.ReadByte(); err == nil {
					stmtBuf.WriteByte(next)
				}
			} else if b == '\'' {
				if peeked, _ := br.Peek(1); len(peeked) == 1 && peeked[0] == '\'' {
					next, _ := br.ReadByte()
					stmtBuf.WriteByte(next)
				} else {
					state = stateNormal
				}
			}

		case stateDoubleQuote:
			stmtBuf.WriteByte(b)
			if b == '\\' {
				if next, err := br.ReadByte(); err == nil {
					stmtBuf.WriteByte(next)
				}
			} else if b == '"' {
				if peeked, _ := br.Peek(1); len(peeked) == 1 && peeked[0] == '"' {
					next, _ := br.ReadByte()
					stmtBuf.WriteByte(next)
				} else {
					state = stateNormal
				}
			}

		case stateBacktick:
			stmtBuf.WriteByte(b)
			if b == '`' {
				if peeked, _ := br.Peek(1); len(peeked) == 1 && peeked[0] == '`' {
					next, _ := br.ReadByte()
					stmtBuf.WriteByte(next)
				} else {
					state = stateNormal
				}
			}

		case stateLineComment:
			if b == '\n' {
				state = stateNormal
				atLineStart = true
			}

		case stateBlockComment:
			if inExecComment {
				stmtBuf.WriteByte(b)
			}
			if b == '*' {
				if peeked, _ := br.Peek(1); len(peeked) == 1 && peeked[0] == '/' {
					next, _ := br.ReadByte()
					if inExecComment {
						stmtBuf.WriteByte(next)
					}
					inExecComment = false
					state = stateNormal
				}
			}
		}
	}

	if lineBuf.Len() > 0 {
		lineStr := strings.TrimSpace(lineBuf.String())
		if _, ok := parseDelimiterDirective(lineStr); !ok {
			stmtBuf.WriteString(lineStr)
		}
	}
	return emitCurrent()
}

func parseDelimiterDirective(line string) (string, bool) {
	fields := strings.Fields(line)
	if len(fields) == 2 && strings.EqualFold(fields[0], "DELIMITER") {
		return fields[1], true
	}
	return "", false
}

func couldBeDelimiterPrefix(buf []byte) bool {
	const keyword = "DELIMITER"
	s := strings.ToUpper(strings.TrimLeft(string(buf), " \t"))
	if len(s) == 0 {
		return true
	}
	if len(s) <= len(keyword) {
		return strings.HasPrefix(keyword, s)
	}
	return strings.HasPrefix(s, keyword+" ") || strings.HasPrefix(s, keyword+"\t")
}

func isHorizontalSpace(b byte) bool {
	return b == ' ' || b == '\t'
}

func isWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}