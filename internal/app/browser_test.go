package app_test

import (
	"testing"

	"github.com/mysqlvault/mysqlvault/internal/app"
	"github.com/mysqlvault/mysqlvault/internal/core/domain"
)

func TestBuildMutationPlanValidationAndSQL(t *testing.T) {
	cols := []domain.ColumnInfo{
		{Name: "id", Key: "PRI"},
		{Name: "email", Key: "UNI"},
		{Name: "bio", Nullable: true},
	}

	// 1. Reject UPDATE without WHERE predicate
	_, err := app.BuildMutationPlan("shop", "users", cols, []domain.RowMutation{
		{Kind: "update", Values: map[string]any{"email": "a@b.com"}},
	})
	if err == nil {
		t.Fatal("expected error when UPDATE has empty WHERE")
	}

	// 2. Reject unknown column name (SQL injection guard)
	_, err = app.BuildMutationPlan("shop", "users", cols, []domain.RowMutation{
		{Kind: "update", Where: map[string]any{"id": 1}, Values: map[string]any{"id = 1; DROP TABLE users --": "x"}},
	})
	if err == nil {
		t.Fatal("expected error for unknown column name")
	}

	// 3. Valid batch: update with NULL, insert, and delete
	plan, err := app.BuildMutationPlan("shop", "users", cols, []domain.RowMutation{
		{
			Kind:   "update",
			Where:  map[string]any{"id": 42},
			Values: map[string]any{"email": "new@acme.io", "bio": nil},
		},
		{
			Kind:   "insert",
			Values: map[string]any{"email": "alice@acme.io", "bio": "Engineer"},
		},
		{
			Kind:  "delete",
			Where: map[string]any{"id": 99},
		},
	})
	if err != nil {
		t.Fatalf("unexpected BuildMutationPlan error: %v", err)
	}
	if len(plan) != 3 {
		t.Fatalf("expected 3 statements, got %d", len(plan))
	}

	wantUpdate := "UPDATE `shop`.`users` SET `bio` = NULL, `email` = ? WHERE `id` = ? LIMIT 1"
	if plan[0].SQL != wantUpdate {
		t.Fatalf("unexpected update SQL:\ngot:  %s\nwant: %s", plan[0].SQL, wantUpdate)
	}
	if len(plan[0].Args) != 2 || plan[0].Args[0] != "new@acme.io" || plan[0].Args[1] != 42 {
		t.Fatalf("unexpected update args: %#v", plan[0].Args)
	}

	wantInsert := "INSERT INTO `shop`.`users` (`bio`, `email`) VALUES (?, ?)"
	if plan[1].SQL != wantInsert {
		t.Fatalf("unexpected insert SQL:\ngot:  %s\nwant: %s", plan[1].SQL, wantInsert)
	}

	wantDelete := "DELETE FROM `shop`.`users` WHERE `id` = ? LIMIT 1"
	if plan[2].SQL != wantDelete {
		t.Fatalf("unexpected delete SQL:\ngot:  %s\nwant: %s", plan[2].SQL, wantDelete)
	}
}
