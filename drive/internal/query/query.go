package query

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	_ "github.com/ncruces/go-sqlite3/driver" // register sqlite3 driver
	"github.com/pkronstrom/svalbard/drive/internal/sqlitefts"
)

// TableSchema describes one table in a SQLite database.
type TableSchema struct {
	Name    string           `json:"name"`
	Columns []string         `json:"columns,omitempty"`
	IsFTS   bool             `json:"is_fts,omitempty"`
	Samples []map[string]any `json:"samples,omitempty"` // first 3 rows when table specified
}

// SchemaInfo describes the schema of a SQLite database. Note says when the
// columns were left out of a long list of tables.
type SchemaInfo struct {
	Database string        `json:"database"`
	Tables   []TableSchema `json:"tables"`
	Note     string        `json:"note,omitempty"`
}

// maxTablesWithColumns is the longest table list described with every
// table's columns; Natural Earth's GeoPackage has 183 layers of about 60
// columns each, more than a model's whole window.
const maxTablesWithColumns = 25

// MaxRows is the most rows Execute returns: a model's window holds no more,
// and a query that never ends must not fill the server's memory.
const MaxRows = 500

// Execute runs one reading SQL statement (SELECT, WITH or EXPLAIN) against the
// named database under driveRoot/data/, read-only. It returns up to MaxRows
// rows as column-keyed maps, and whether more were left out. Cancelling ctx
// stops the query.
func Execute(ctx context.Context, driveRoot, database, sqlQuery string) ([]map[string]any, bool, error) {
	if err := readingStatement(sqlQuery); err != nil {
		return nil, false, err
	}
	dbPath, err := resolvePath(driveRoot, database)
	if err != nil {
		return nil, false, err
	}

	db, err := openReadOnly(dbPath)
	if err != nil {
		return nil, false, err
	}
	defer db.Close()

	rows, err := db.QueryContext(ctx, sqlQuery)
	if err == nil {
		defer rows.Close()
		var results []map[string]any
		var truncated bool
		results, truncated, err = scanRowsIntoMaps(rows, MaxRows)
		if err == nil {
			return results, truncated, nil
		}
	}
	// SQLite reports a cancelled query as interrupted; name the cause.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, false, fmt.Errorf("query stopped: %w", ctxErr)
	}
	return nil, false, fmt.Errorf("query failed: %w", err)
}

// readingStatement accepts a single statement that starts with SELECT, WITH
// or EXPLAIN. A read-only connection still runs ATTACH and VACUUM INTO, which
// create files anywhere this user may write, so everything else is refused.
func readingStatement(sqlQuery string) error {
	first, rest := splitStatement(sqlQuery)
	if strings.TrimSpace(stripComments(rest)) != "" {
		return fmt.Errorf("only one statement may be run at a time")
	}
	keyword := strings.ToUpper(strings.TrimSpace(stripComments(first)))
	if end := strings.IndexFunc(keyword, func(r rune) bool { return !unicode.IsLetter(r) }); end >= 0 {
		keyword = keyword[:end]
	}
	switch keyword {
	case "SELECT", "WITH", "EXPLAIN":
		return nil
	}
	return fmt.Errorf("only SELECT, WITH and EXPLAIN statements may be run, not %q", keyword)
}

// splitStatement splits sql at its first semicolon outside quotes and
// comments, dropping the semicolon.
func splitStatement(sql string) (first, rest string) {
	for i := 0; i < len(sql); i++ {
		switch c := sql[i]; {
		case c == '\'' || c == '"' || c == '`':
			if end := strings.IndexByte(sql[i+1:], c); end >= 0 {
				i += end + 1
			} else {
				return sql, ""
			}
		case c == '[':
			if end := strings.IndexByte(sql[i+1:], ']'); end >= 0 {
				i += end + 1
			} else {
				return sql, ""
			}
		case c == '-' && strings.HasPrefix(sql[i:], "--"):
			if end := strings.IndexByte(sql[i:], '\n'); end >= 0 {
				i += end
			} else {
				return sql, ""
			}
		case c == '/' && strings.HasPrefix(sql[i:], "/*"):
			if end := strings.Index(sql[i+2:], "*/"); end >= 0 {
				i += end + 3
			} else {
				return sql, ""
			}
		case c == ';':
			return sql[:i], sql[i+1:]
		}
	}
	return sql, ""
}

// stripComments removes the comments that lead a statement, so its first
// keyword can be read. Only leading comments matter for that.
func stripComments(sql string) string {
	for {
		sql = strings.TrimLeftFunc(sql, unicode.IsSpace)
		switch {
		case strings.HasPrefix(sql, "--"):
			end := strings.IndexByte(sql, '\n')
			if end < 0 {
				return ""
			}
			sql = sql[end+1:]
		case strings.HasPrefix(sql, "/*"):
			end := strings.Index(sql, "*/")
			if end < 0 {
				return ""
			}
			sql = sql[end+2:]
		default:
			return sql
		}
	}
}

// scanRowsIntoMaps reads up to limit rows into column→value maps, converting
// []byte values to string for JSON-friendliness, and reports whether rows
// were left out. A limit below 1 reads every row.
func scanRowsIntoMaps(rows *sql.Rows, limit int) ([]map[string]any, bool, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, false, fmt.Errorf("reading columns: %w", err)
	}

	var results []map[string]any
	for rows.Next() {
		if limit > 0 && len(results) == limit {
			return results, true, rows.Err()
		}
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, false, fmt.Errorf("scanning row: %w", err)
		}

		row := make(map[string]any, len(cols))
		for i, col := range cols {
			if b, ok := values[i].([]byte); ok {
				row[col] = blobValue(b)
			} else {
				row[col] = values[i]
			}
		}
		results = append(results, row)
	}
	return results, false, rows.Err()
}

// blobValue returns text stored as bytes as a string and anything else by its
// size: binary means nothing to a model and a country's shape is megabytes.
func blobValue(b []byte) string {
	if utf8.Valid(b) && !bytes.ContainsRune(b, 0) {
		return string(b)
	}
	if bytes.HasPrefix(b, []byte("GP")) && len(b) >= 8 {
		return fmt.Sprintf("<GeoPackage geometry, %d bytes>", len(b))
	}
	return fmt.Sprintf("<blob, %d bytes>", len(b))
}

// Describe returns schema information for a database. If table is non-empty,
// it returns columns, FTS status, and sample rows for that specific table.
// If table is empty, it returns all tables with their columns.
func Describe(driveRoot, database, table string) (SchemaInfo, error) {
	dbPath, err := resolvePath(driveRoot, database)
	if err != nil {
		return SchemaInfo{}, err
	}

	db, err := openReadOnly(dbPath)
	if err != nil {
		return SchemaInfo{}, err
	}
	defer db.Close()

	info := SchemaInfo{Database: database}

	if table != "" {
		ts, err := describeTable(db, table)
		if err != nil {
			return SchemaInfo{}, err
		}
		info.Tables = []TableSchema{ts}
	} else {
		tables, err := listTables(db, isGeoPackage(dbPath))
		if err != nil {
			return SchemaInfo{}, err
		}
		if len(tables) > maxTablesWithColumns {
			for i := range tables {
				tables[i].Columns = nil
			}
			info.Note = fmt.Sprintf("%d tables, so their columns are left out: describe one table to see its columns and sample rows.", len(tables))
		}
		info.Tables = tables
	}

	return info, nil
}

// resolvePath validates the database name and builds the full path.
// It rejects path traversal attempts.
func resolvePath(driveRoot, database string) (string, error) {
	if database == "" {
		return "", fmt.Errorf("database name is required")
	}
	if strings.Contains(database, "..") ||
		strings.Contains(database, "/") ||
		strings.Contains(database, "\\") {
		return "", fmt.Errorf("invalid database name: %q", database)
	}
	return filepath.Join(driveRoot, "data", database), nil
}

// openReadOnly opens a SQLite database read-only. Read-only mode alone does
// not stop ATTACH or VACUUM INTO; Execute refuses those before opening.
func openReadOnly(dbPath string) (*sql.DB, error) {
	// query_only on every connection is a second guard behind Execute's
	// statement check: it refuses anything that writes, VACUUM INTO included.
	dsn := sqlitefts.ReadOnlyDSN(dbPath) + "&_pragma=query_only(1)"
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	return db, nil
}

// isGeoPackage reports whether a database is a GeoPackage, by its extension.
func isGeoPackage(dbPath string) bool {
	return strings.EqualFold(filepath.Ext(dbPath), ".gpkg")
}

// listTables returns all user tables with their columns; for a GeoPackage
// only its layers (the tables gpkg_contents lists), not its metadata and
// spatial index tables.
func listTables(db *sql.DB, geoPackage bool) ([]TableSchema, error) {
	listing := "SELECT name, sql FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name"
	if geoPackage {
		listing = "SELECT name, sql FROM sqlite_master WHERE type='table' AND name IN (SELECT table_name FROM gpkg_contents) ORDER BY name"
	}
	rows, err := db.Query(listing)
	if err != nil {
		return nil, fmt.Errorf("listing tables: %w", err)
	}
	defer rows.Close()

	var tables []TableSchema
	for rows.Next() {
		var name string
		var createSQL sql.NullString
		if err := rows.Scan(&name, &createSQL); err != nil {
			return nil, fmt.Errorf("scanning table: %w", err)
		}

		cols, err := tableColumns(db, name)
		if err != nil {
			return nil, err
		}

		ts := TableSchema{
			Name:    name,
			Columns: cols,
			IsFTS:   isFTSTable(createSQL.String),
		}
		tables = append(tables, ts)
	}
	return withoutFTSShadows(tables), rows.Err()
}

// withoutFTSShadows drops the tables SQLite keeps behind a full-text index
// (medicines_fts_data, _idx, _docsize, …). They hold the index's internals,
// not rows a person or an agent would query; the index table itself stays.
func withoutFTSShadows(tables []TableSchema) []TableSchema {
	var indexes []string
	for _, t := range tables {
		if t.IsFTS {
			indexes = append(indexes, t.Name+"_")
		}
	}
	return slices.DeleteFunc(tables, func(t TableSchema) bool {
		for _, prefix := range indexes {
			switch strings.TrimPrefix(t.Name, prefix) {
			case t.Name:
			case "data", "idx", "content", "docsize", "config", "segments", "segdir", "stat":
				return true
			}
		}
		return false
	})
}

// describeTable validates the table name against sqlite_master and returns
// its full schema with sample rows.
func describeTable(db *sql.DB, table string) (TableSchema, error) {
	// Validate table exists in sqlite_master (prevents SQL injection).
	var createSQL sql.NullString
	err := db.QueryRow(
		"SELECT sql FROM sqlite_master WHERE type='table' AND name=?", table,
	).Scan(&createSQL)
	if err == sql.ErrNoRows {
		return TableSchema{}, fmt.Errorf("table not found: %q", table)
	}
	if err != nil {
		return TableSchema{}, fmt.Errorf("validating table: %w", err)
	}

	cols, err := tableColumns(db, table)
	if err != nil {
		return TableSchema{}, err
	}

	ts := TableSchema{
		Name:    table,
		Columns: cols,
		IsFTS:   isFTSTable(createSQL.String),
	}

	samples, err := sampleRows(db, table)
	if err != nil {
		return TableSchema{}, err
	}
	ts.Samples = samples

	return ts, nil
}

// tableColumns returns the column names for a validated table.
func tableColumns(db *sql.DB, table string) ([]string, error) {
	// table is already validated against sqlite_master.
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%q)", table))
	if err != nil {
		return nil, fmt.Errorf("reading columns for %q: %w", table, err)
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull int
		var dfltValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dfltValue, &pk); err != nil {
			return nil, fmt.Errorf("scanning column info: %w", err)
		}
		cols = append(cols, name)
	}
	return cols, rows.Err()
}

// isFTSTable checks whether a CREATE TABLE statement uses FTS4 or FTS5.
func isFTSTable(createSQL string) bool {
	upper := strings.ToUpper(createSQL)
	return strings.Contains(upper, "FTS5") || strings.Contains(upper, "FTS4")
}

// sampleRows returns the first 3 rows from a validated table.
func sampleRows(db *sql.DB, table string) ([]map[string]any, error) {
	// table is already validated against sqlite_master.
	rows, err := db.Query(fmt.Sprintf("SELECT * FROM %q LIMIT 3", table))
	if err != nil {
		return nil, fmt.Errorf("sampling rows: %w", err)
	}
	defer rows.Close()

	samples, _, err := scanRowsIntoMaps(rows, 0)
	return samples, err
}
