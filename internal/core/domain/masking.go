package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

type MaskStrategy string

const (
	MaskRedact  MaskStrategy = "redact"
	MaskNull    MaskStrategy = "null"
	MaskHash    MaskStrategy = "hash"
	MaskEmail   MaskStrategy = "email"
	MaskPhone   MaskStrategy = "phone"
	MaskPartial MaskStrategy = "partial"
	MaskFake    MaskStrategy = "fake"
)

type MaskRule struct {
	Table       string       `json:"table"`
	Column      string       `json:"column"`
	Strategy    MaskStrategy `json:"strategy"`
	Replacement string       `json:"replacement,omitempty"`
	KeepPrefix  int          `json:"keep_prefix,omitempty"`
	KeepSuffix  int          `json:"keep_suffix,omitempty"`
}

type CompiledMaskRule struct {
	Strategy    MaskStrategy
	Replacement string
	KeepPrefix  int
	KeepSuffix  int
	Salt        string
}

type Masker struct {
	salt       string
	exactDBTbl map[string]*CompiledMaskRule // "db.table.col"
	exactTbl   map[string]*CompiledMaskRule // "table.col"
	wildcard   map[string]*CompiledMaskRule // "*.col"
}

func NewMasker(rules []MaskRule, salt string) (*Masker, error) {
	if len(rules) == 0 {
		return nil, nil
	}
	if salt == "" {
		var rnd [16]byte
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, fmt.Errorf("generate masking salt: %w", err)
		}
		salt = hex.EncodeToString(rnd[:])
	}

	m := &Masker{
		salt:       salt,
		exactDBTbl: make(map[string]*CompiledMaskRule),
		exactTbl:   make(map[string]*CompiledMaskRule),
		wildcard:   make(map[string]*CompiledMaskRule),
	}

	for i, r := range rules {
		col := normalizeIdentToken(r.Column)
		if col == "" {
			return nil, fmt.Errorf("mask rule #%d: column name is required", i+1)
		}
		strat := MaskStrategy(strings.ToLower(strings.TrimSpace(string(r.Strategy))))
		switch strat {
		case MaskRedact, MaskNull, MaskHash, MaskEmail, MaskPhone, MaskPartial, MaskFake:
		default:
			return nil, fmt.Errorf("mask rule #%d (%s): unsupported strategy %q", i+1, r.Column, r.Strategy)
		}

		compiled := &CompiledMaskRule{
			Strategy:    strat,
			Replacement: r.Replacement,
			KeepPrefix:  r.KeepPrefix,
			KeepSuffix:  r.KeepSuffix,
			Salt:        salt,
		}
		if compiled.Strategy == MaskRedact && compiled.Replacement == "" {
			compiled.Replacement = "[REDACTED]"
		}
		if compiled.Strategy == MaskPartial && compiled.KeepPrefix == 0 && compiled.KeepSuffix == 0 {
			compiled.KeepPrefix = 2
			compiled.KeepSuffix = 2
		}

		tblRaw := strings.TrimSpace(r.Table)
		if tblRaw == "" || tblRaw == "*" {
			m.wildcard[col] = compiled
			continue
		}

		parts := strings.Split(tblRaw, ".")
		switch len(parts) {
		case 1:
			t := normalizeIdentToken(parts[0])
			if t == "*" {
				m.wildcard[col] = compiled
			} else {
				m.exactTbl[t+"."+col] = compiled
			}
		case 2:
			db := normalizeIdentToken(parts[0])
			t := normalizeIdentToken(parts[1])
			if db == "*" || db == "" {
				m.exactTbl[t+"."+col] = compiled
			} else {
				m.exactDBTbl[db+"."+t+"."+col] = compiled
			}
		default:
			return nil, fmt.Errorf("mask rule #%d: invalid table reference %q", i+1, r.Table)
		}
	}

	return m, nil
}

// ForColumn returns the highest-precedence compiled rule for db.table.column, or nil if unmasked.
func (m *Masker) ForColumn(dbName, tableName, colName string) *CompiledMaskRule {
	if m == nil {
		return nil
	}
	db := normalizeIdentToken(dbName)
	tbl := normalizeIdentToken(tableName)
	col := normalizeIdentToken(colName)

	if db != "" && tbl != "" {
		if r, ok := m.exactDBTbl[db+"."+tbl+"."+col]; ok {
			return r
		}
	}
	if tbl != "" {
		if r, ok := m.exactTbl[tbl+"."+col]; ok {
			return r
		}
	}
	return m.wildcard[col]
}

// Apply transforms a non-nil raw column value according to the rule.
// Returns (nil, true) when the resulting SQL literal should be NULL.
func (r *CompiledMaskRule) Apply(raw []byte) ([]byte, bool) {
	if raw == nil || r == nil || r.Strategy == MaskNull {
		return nil, true
	}

	orig := string(raw)
	switch r.Strategy {
	case MaskRedact:
		return []byte(r.Replacement), false

	case MaskHash:
		return []byte(saltedDigestHex(r.Salt, orig)), false

	case MaskEmail:
		digest := saltedDigestHex(r.Salt, orig)[:10]
		domainPart := "example.com"
		if at := strings.LastIndexByte(orig, '@'); at >= 0 && at+1 < len(orig) {
			d := strings.TrimSpace(orig[at+1:])
			if d != "" {
				domainPart = strings.ToLower(d)
			}
		}
		return []byte(fmt.Sprintf("user_%s@%s", digest, domainPart)), false

	case MaskPhone:
		return []byte(maskPhoneValue(orig)), false

	case MaskPartial:
		return []byte(maskPartialValue(orig, r.KeepPrefix, r.KeepSuffix)), false

	case MaskFake:
		if r.Replacement != "" {
			return []byte(r.Replacement), false
		}
		digest := saltedDigestHex(r.Salt, orig)[:6]
		return []byte("Masked_" + digest), false

	default:
		return []byte("[REDACTED]"), false
	}
}

func saltedDigestHex(salt, val string) string {
	sum := sha256.Sum256([]byte(salt + ":" + val))
	return hex.EncodeToString(sum[:])
}

func maskPhoneValue(s string) string {
	runes := []rune(s)
	var digitIdx []int
	for i, ch := range runes {
		if ch >= '0' && ch <= '9' {
			digitIdx = append(digitIdx, i)
		}
	}
	if len(digitIdx) <= 4 {
		return strings.Repeat("*", len(runes))
	}
	// Preserve first 1-2 country/prefix digits and last 4 digits; mask the rest.
	keepStart := 1
	if len(digitIdx) >= 10 {
		keepStart = 2
	}
	for idx := keepStart; idx < len(digitIdx)-4; idx++ {
		runes[digitIdx[idx]] = '*'
	}
	return string(runes)
}

func maskPartialValue(s string, keepPrefix, keepSuffix int) string {
	runes := []rune(s)
	n := len(runes)
	if keepPrefix < 0 {
		keepPrefix = 0
	}
	if keepSuffix < 0 {
		keepSuffix = 0
	}
	if n <= keepPrefix+keepSuffix {
		if n <= 1 {
			return "*"
		}
		return string(runes[0]) + strings.Repeat("*", n-1)
	}
	maskedLen := n - keepPrefix - keepSuffix
	if maskedLen > 8 {
		maskedLen = 8
	}
	return string(runes[:keepPrefix]) + strings.Repeat("*", maskedLen) + string(runes[n-keepSuffix:])
}

func normalizeIdentToken(s string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(s), "`"))
}

// ParseMaskSpec parses CLI --mask expressions of the form:
//
//	"table.column:strategy" or "table.column:strategy:replacement" or "db.table.column:strategy"
func ParseMaskSpec(spec string) (MaskRule, error) {
	parts := strings.SplitN(strings.TrimSpace(spec), ":", 3)
	if len(parts) < 2 {
		return MaskRule{}, fmt.Errorf("invalid --mask %q: expected table.column:strategy[:replacement]", spec)
	}
	target := strings.TrimSpace(parts[0])
	strategy := MaskStrategy(strings.ToLower(strings.TrimSpace(parts[1])))
	var replacement string
	if len(parts) == 3 {
		replacement = parts[2]
	}

	dotIdx := strings.LastIndexByte(target, '.')
	if dotIdx <= 0 || dotIdx == len(target)-1 {
		return MaskRule{}, fmt.Errorf("invalid --mask target %q: expected table.column or *.column", target)
	}

	return MaskRule{
		Table:       target[:dotIdx],
		Column:      target[dotIdx+1:],
		Strategy:    strategy,
		Replacement: replacement,
	}, nil
}

// SuggestPIIMaskRules inspects a table's columns and proposes default masking rules for common PII fields.
func SuggestPIIMaskRules(tableName string, columns []ColumnInfo) []MaskRule {
	var out []MaskRule
	for _, col := range columns {
		c := strings.ToLower(col.Name)
		switch {
		case strings.Contains(c, "email"):
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskEmail})
		case strings.Contains(c, "phone") || strings.Contains(c, "mobile") || strings.Contains(c, "tel"):
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskPhone})
		case strings.Contains(c, "password") || strings.Contains(c, "passwd") ||
			strings.Contains(c, "secret") || strings.Contains(c, "token") || strings.Contains(c, "api_key"):
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskNull})
		case strings.Contains(c, "ssn") || strings.Contains(c, "national_id") ||
			strings.Contains(c, "passport") || strings.Contains(c, "credit_card") ||
			strings.Contains(c, "card_number") || strings.Contains(c, "iban"):
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskPartial, KeepPrefix: 0, KeepSuffix: 4})
		case c == "first_name" || c == "last_name" || c == "full_name" || c == "name" ||
			strings.Contains(c, "address") || strings.Contains(c, "street"):
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskFake})
		case strings.Contains(c, "ip_addr") || c == "ip":
			out = append(out, MaskRule{Table: tableName, Column: col.Name, Strategy: MaskRedact, Replacement: "0.0.0.0"})
		}
	}
	return out
}
