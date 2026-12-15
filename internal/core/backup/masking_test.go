package backup_test

import (
	"strings"
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/core/backup"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

func TestMaskerStrategiesAndNullPreservation(t *testing.T) {
	masker, err := domain.NewMasker([]domain.MaskRule{
		{Table: "users", Column: "email", Strategy: domain.MaskEmail},
		{Table: "users", Column: "phone", Strategy: domain.MaskPhone},
		{Table: "users", Column: "ssn", Strategy: domain.MaskPartial, KeepPrefix: 0, KeepSuffix: 4},
		{Table: "users", Column: "password_hash", Strategy: domain.MaskNull},
		{Table: "users", Column: "secret_note", Strategy: domain.MaskRedact, Replacement: "O'Reilly [REDACTED]"},
		{Table: "*.audit_user", Column: "user_ref", Strategy: domain.MaskHash},
		{Table: "shop_db.users", Column: "email", Strategy: domain.MaskRedact, Replacement: "override@test.local"},
	}, "fixed-test-salt")
	if err != nil {
		t.Fatalf("NewMasker failed: %v", err)
	}

	// 1. Precedence: db.table.col overrides table.col
	rOverride := masker.ForColumn("shop_db", "users", "email")
	if got := backup.FormatMaskedSQLValue([]byte("alice@acme.org"), "VARCHAR", rOverride); got != "'override@test.local'" {
		t.Fatalf("expected db-qualified override, got %s", got)
	}

	// 2. Email masking preserves domain & determinism
	rEmail := masker.ForColumn("other_db", "users", "email")
	e1 := backup.FormatMaskedSQLValue([]byte("alice@acme.org"), "VARCHAR", rEmail)
	e2 := backup.FormatMaskedSQLValue([]byte("alice@acme.org"), "VARCHAR", rEmail)
	if e1 != e2 || !strings.HasSuffix(e1, "@acme.org'") || !strings.HasPrefix(e1, "'user_") {
		t.Fatalf("unexpected email mask output: %s vs %s", e1, e2)
	}

	// 3. Phone masking keeps country/last 4 digits
	rPhone := masker.ForColumn("other_db", "users", "phone")
	if got := backup.FormatMaskedSQLValue([]byte("+254712345678"), "VARCHAR", rPhone); got != "'+25******5678'" {
		t.Fatalf("unexpected phone mask: %s", got)
	}

	// 4. Partial masking
	rSSN := masker.ForColumn("other_db", "users", "ssn")
	if got := backup.FormatMaskedSQLValue([]byte("123-45-6789"), "VARCHAR", rSSN); got != "'*******6789'" {
		t.Fatalf("unexpected partial mask: %s", got)
	}

	// 5. Null strategy & SQL NULL preservation
	rNull := masker.ForColumn("other_db", "users", "password_hash")
	if got := backup.FormatMaskedSQLValue([]byte("$2a$10$hash"), "VARCHAR", rNull); got != "NULL" {
		t.Fatalf("expected NULL for MaskNull, got %s", got)
	}
	if got := backup.FormatMaskedSQLValue(nil, "VARCHAR", rEmail); got != "NULL" {
		t.Fatalf("expected SQL NULL to remain NULL, got %s", got)
	}

	// 6. SQL escaping on custom replacement strings
	rNote := masker.ForColumn("other_db", "users", "secret_note")
	if got := backup.FormatMaskedSQLValue([]byte("sensitive"), "TEXT", rNote); got != `'O\'Reilly [REDACTED]'` {
		t.Fatalf("expected properly escaped SQL string, got %s", got)
	}
}

func TestParseMaskSpec(t *testing.T) {
	r, err := domain.ParseMaskSpec("users.email:email")
	if err != nil || r.Table != "users" || r.Column != "email" || r.Strategy != domain.MaskEmail {
		t.Fatalf("unexpected parse result: %+v, err=%v", r, err)
	}

	r2, err := domain.ParseMaskSpec("users.ip_address:redact:0.0.0.0")
	if err != nil || r2.Replacement != "0.0.0.0" {
		t.Fatalf("unexpected replacement parse: %+v, err=%v", r2, err)
	}
}
