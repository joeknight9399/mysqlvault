package domain

import "strings"

// TableFilter evaluates include/exclude table lists supporting both plain table names
// ("orders") and schema-qualified names ("shop_db.orders").
type TableFilter struct {
	hasIncludes bool
	includeSet  map[string]bool
	excludeSet  map[string]bool
}

func NewTableFilter(includeTables, excludeTables []string) TableFilter {
	tf := TableFilter{
		includeSet: make(map[string]bool),
		excludeSet: make(map[string]bool),
	}
	for _, raw := range includeTables {
		norm := normalizeTableToken(raw)
		if norm != "" {
			tf.hasIncludes = true
			tf.includeSet[norm] = true
		}
	}
	for _, raw := range excludeTables {
		norm := normalizeTableToken(raw)
		if norm != "" {
			tf.excludeSet[norm] = true
		}
	}
	return tf
}

func (tf TableFilter) IsActive() bool {
	return tf.hasIncludes || len(tf.excludeSet) > 0
}

func (tf TableFilter) HasExplicitIncludes() bool {
	return tf.hasIncludes
}

func (tf TableFilter) Allows(dbName, tableName string) bool {
	tbl := strings.ToLower(strings.Trim(strings.TrimSpace(tableName), "`"))
	if tbl == "" {
		return false
	}
	db := strings.ToLower(strings.Trim(strings.TrimSpace(dbName), "`"))
	qualified := tbl
	if db != "" {
		qualified = db + "." + tbl
	}

	if tf.excludeSet[tbl] || (db != "" && tf.excludeSet[qualified]) {
		return false
	}
	if tf.hasIncludes {
		return tf.includeSet[tbl] || (db != "" && tf.includeSet[qualified])
	}
	return true
}

func normalizeTableToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	parts := strings.Split(s, ".")
	for i, p := range parts {
		parts[i] = strings.ToLower(strings.Trim(strings.TrimSpace(p), "`"))
	}
	return strings.Join(parts, ".")
}
