package r18

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const copy_prefix = "COPY public."

type copy_header struct {
	table_name string
	columns    []string
}

func import_dump(ctx context.Context, db *sql.DB, reader io.Reader) (map[string]int64, error) {
	buffered_reader := bufio.NewReaderSize(reader, 256*1024)
	row_counts := make(map[string]int64)

	for {
		line, err := read_line(buffered_reader)
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("read r18 dump: %w", err)
		}
		if !strings.HasPrefix(line, copy_prefix) {
			continue
		}

		header, err := parse_copy_header(line)
		if err != nil {
			return nil, err
		}
		row_count, err := import_copy_table(ctx, db, buffered_reader, header)
		if err != nil {
			return nil, err
		}
		if _, imported := imported_tables[header.table_name]; imported {
			row_counts[header.table_name] = row_count
		}
	}

	if row_counts["derived_video"] == 0 {
		return nil, fmt.Errorf("r18 dump did not contain any derived_video rows")
	}
	return row_counts, nil
}

func parse_copy_header(line string) (copy_header, error) {
	if !strings.HasPrefix(line, copy_prefix) || !strings.HasSuffix(line, ") FROM stdin;") {
		return copy_header{}, fmt.Errorf("invalid r18 COPY header: %q", line)
	}

	remainder := strings.TrimPrefix(line, copy_prefix)
	table_name, column_part, found := strings.Cut(remainder, " (")
	if !found || table_name == "" {
		return copy_header{}, fmt.Errorf("invalid r18 COPY table header: %q", line)
	}
	column_part = strings.TrimSuffix(column_part, ") FROM stdin;")
	raw_columns := strings.Split(column_part, ",")
	columns := make([]string, 0, len(raw_columns))
	for _, raw_column := range raw_columns {
		column_name := strings.Trim(strings.TrimSpace(raw_column), `"`)
		if column_name == "" {
			return copy_header{}, fmt.Errorf("invalid empty column in r18 COPY header: %q", line)
		}
		columns = append(columns, column_name)
	}
	return copy_header{table_name: table_name, columns: columns}, nil
}

func import_copy_table(ctx context.Context, db *sql.DB, reader *bufio.Reader, header copy_header) (int64, error) {
	indices, columns, err := selected_columns(header.table_name, header.columns)
	if err != nil {
		return 0, err
	}
	if len(columns) == 0 {
		return skip_copy_table(ctx, reader, header.table_name)
	}

	transaction, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin r18 import transaction for %s: %w", header.table_name, err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = transaction.Rollback()
		}
	}()

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(columns)), ",")
	statement_text := fmt.Sprintf(
		"INSERT INTO %s (%s) VALUES (%s)",
		header.table_name,
		strings.Join(columns, ","),
		placeholders,
	)
	statement, err := transaction.PrepareContext(ctx, statement_text)
	if err != nil {
		return 0, fmt.Errorf("prepare r18 import for %s: %w", header.table_name, err)
	}
	defer statement.Close()

	var row_count int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		line, err := read_line(reader)
		if err != nil {
			return 0, fmt.Errorf("read r18 COPY data for %s: %w", header.table_name, err)
		}
		if line == `\.` {
			break
		}

		raw_values := strings.Split(line, "\t")
		if len(raw_values) != len(header.columns) {
			return 0, fmt.Errorf(
				"r18 COPY row for %s has %d fields, expected %d",
				header.table_name,
				len(raw_values),
				len(header.columns),
			)
		}
		values := make([]interface{}, 0, len(indices))
		for _, index := range indices {
			value, err := decode_copy_value(raw_values[index])
			if err != nil {
				return 0, fmt.Errorf("decode r18 COPY value for %s: %w", header.table_name, err)
			}
			values = append(values, value)
		}
		if _, err := statement.ExecContext(ctx, values...); err != nil {
			return 0, fmt.Errorf("insert r18 row into %s: %w", header.table_name, err)
		}
		row_count++
	}

	if err := statement.Close(); err != nil {
		return 0, fmt.Errorf("close r18 import statement for %s: %w", header.table_name, err)
	}
	if err := transaction.Commit(); err != nil {
		return 0, fmt.Errorf("commit r18 import for %s: %w", header.table_name, err)
	}
	committed = true
	return row_count, nil
}

func skip_copy_table(ctx context.Context, reader *bufio.Reader, table_name string) (int64, error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		line, err := read_line(reader)
		if err != nil {
			return 0, fmt.Errorf("skip r18 COPY data for %s: %w", table_name, err)
		}
		if line == `\.` {
			return 0, nil
		}
	}
}

func read_line(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	line = strings.TrimSuffix(line, "\n")
	line = strings.TrimSuffix(line, "\r")
	return line, nil
}

func decode_copy_value(raw_value string) (interface{}, error) {
	if raw_value == `\N` {
		return nil, nil
	}
	if !strings.ContainsRune(raw_value, '\\') {
		return raw_value, nil
	}

	var builder strings.Builder
	builder.Grow(len(raw_value))
	for index := 0; index < len(raw_value); index++ {
		character := raw_value[index]
		if character != '\\' {
			builder.WriteByte(character)
			continue
		}
		index++
		if index >= len(raw_value) {
			return nil, fmt.Errorf("trailing backslash")
		}

		escaped := raw_value[index]
		switch escaped {
		case 'b':
			builder.WriteByte('\b')
		case 'f':
			builder.WriteByte('\f')
		case 'n':
			builder.WriteByte('\n')
		case 'r':
			builder.WriteByte('\r')
		case 't':
			builder.WriteByte('\t')
		case 'v':
			builder.WriteByte('\v')
		case '\\':
			builder.WriteByte('\\')
		case 'x':
			if index+2 >= len(raw_value) {
				return nil, fmt.Errorf("incomplete hexadecimal escape")
			}
			hex_value, err := strconv.ParseUint(raw_value[index+1:index+3], 16, 8)
			if err != nil {
				return nil, fmt.Errorf("invalid hexadecimal escape: %w", err)
			}
			builder.WriteByte(byte(hex_value))
			index += 2
		default:
			if escaped >= '0' && escaped <= '7' {
				end_index := index + 1
				for end_index < len(raw_value) && end_index < index+3 && raw_value[end_index] >= '0' && raw_value[end_index] <= '7' {
					end_index++
				}
				octal_value, err := strconv.ParseUint(raw_value[index:end_index], 8, 8)
				if err != nil {
					return nil, fmt.Errorf("invalid octal escape: %w", err)
				}
				builder.WriteByte(byte(octal_value))
				index = end_index - 1
				continue
			}
			builder.WriteByte(escaped)
		}
	}
	return builder.String(), nil
}
