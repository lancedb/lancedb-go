// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/apache/arrow/go/v17/arrow"

	"github.com/lancedb/lancedb-go/pkg/contracts"
	"github.com/lancedb/lancedb-go/pkg/internal"
	"github.com/lancedb/lancedb-go/pkg/lancedb"
)

// TestMutationRejectsEmbeddedNUL covers every Go string that reaches a DML
// statement as an identifier or predicate. A NUL would terminate the C string
// before the intended value, so these calls must fail before native code and
// leave the table unchanged.
func TestMutationRejectsEmbeddedNUL(t *testing.T) {
	table, cleanup := newLegacyUpdateTable(t)
	defer cleanup()
	ctx := context.Background()
	before, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}

	requireNUL := nulRejection(t)

	requireNUL("update predicate", table.Update(ctx, "id = 1\x00 OR 1=1", map[string]interface{}{"text": "changed"}))
	requireNUL("update column", table.Update(ctx, "id = 1", map[string]interface{}{"text\x00shadow": "changed"}))
	requireNUL("update value", table.Update(ctx, "id = 1", map[string]interface{}{"text": "changed\x00tail"}))
	requireNUL("delete predicate", table.Delete(ctx, "id = 1\x00 OR 1=1"))

	updates, ok := table.(contracts.ITableUpdateExpr)
	if !ok {
		t.Fatal("table does not expose ITableUpdateExpr")
	}
	requireNUL("update_expr predicate", mustUpdateExpr(updates, ctx, "id = 1\x00", []contracts.UpdateAssignment{{Column: "text", Expr: "'x'"}}))
	requireNUL("update_expr column", mustUpdateExpr(updates, ctx, "", []contracts.UpdateAssignment{{Column: "text\x00shadow", Expr: "'x'"}}))
	requireNUL("update_expr expression", mustUpdateExpr(updates, ctx, "", []contracts.UpdateAssignment{{Column: "text", Expr: "'x'\x00"}}))

	concrete := asMergeInsertTable(t, table)
	requireNUL("merge_insert on", mergeError(concrete.MergeInsert([]string{"id\x00"}).WhenNotMatchedInsertAll(), ctx))
	condition := "id = 1\x00"
	requireNUL("merge_insert condition", mergeError(concrete.MergeInsert([]string{"id"}).WhenMatchedUpdateAll(&condition).WhenNotMatchedInsertAll(), ctx))
	filter := "id = 1\x00"
	requireNUL("merge_insert filter", mergeError(concrete.MergeInsert([]string{"id"}).WhenNotMatchedBySourceDelete(&filter), ctx))

	after, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version after failed mutations: %v", err)
	}
	if after != before {
		t.Fatalf("failed mutations advanced version from %d to %d", before, after)
	}
	for id, want := range map[int64]string{1: "one", 2: "two", 3: "three"} {
		if got, _ := rowText(t, table, id); got != want {
			t.Fatalf("row %d text = %q, want %q", id, got, want)
		}
	}
}

func nulRejection(t *testing.T) func(name string, err error) {
	return func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s succeeded", name)
		}
		if !strings.Contains(err.Error(), "embedded NUL") {
			t.Fatalf("%s error = %v, want an embedded NUL rejection", name, err)
		}
	}
}

func mustUpdateExpr(updates contracts.ITableUpdateExpr, ctx context.Context, filter string, assignments []contracts.UpdateAssignment) error {
	_, err := updates.UpdateExpr(ctx, filter, assignments)
	return err
}

func mergeError(builder contracts.IMergeInsertBuilder, ctx context.Context) error {
	_, err := builder.Execute(ctx, nil)
	return err
}

func TestTableNamesRejectEmbeddedNUL(t *testing.T) {
	ctx := context.Background()
	conn, err := lancedb.Connect(ctx, t.TempDir(), nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close()
	schema, err := internal.NewSchema(arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Int64, Nullable: false},
	}, nil))
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	name := "items\x00shadow"
	for label, call := range map[string]func() error{
		"create": func() error {
			_, err := conn.CreateTable(ctx, name, schema)
			return err
		},
		"open": func() error {
			_, err := conn.OpenTable(ctx, name)
			return err
		},
		"drop": func() error {
			return conn.DropTable(ctx, name)
		},
	} {
		err := call()
		if err == nil || !strings.Contains(err.Error(), "embedded NUL") {
			t.Fatalf("%s table name error = %v, want an embedded NUL rejection", label, err)
		}
	}
	names, err := conn.TableNames(ctx)
	if err != nil {
		t.Fatalf("table names: %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("NUL-named table was created: %v", names)
	}
}

// TestSchemaEvolutionRejectsEmbeddedNUL covers column names and expressions
// passed to AddColumns, AlterColumns and DropColumns. A truncated name would
// otherwise target a different column, for example dropping "text" when asked
// to drop "text\x00shadow".
func TestSchemaEvolutionRejectsEmbeddedNUL(t *testing.T) {
	table, cleanup := newLegacyUpdateTable(t)
	defer cleanup()
	ctx := context.Background()
	evolve, ok := table.(contracts.ITableSchemaEvolve)
	if !ok {
		t.Fatal("table does not expose ITableSchemaEvolve")
	}
	beforeVersion, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	beforeSchema, err := table.Schema(ctx)
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	requireNUL := nulRejection(t)

	addColumns := func(name, expression string) error {
		_, err := evolve.AddColumns(ctx, []contracts.NewColumnTransform{{Name: name, Expression: expression}})
		return err
	}
	requireNUL("add_columns name", addColumns("extra\x00shadow", "id * 2"))
	requireNUL("add_columns expression", addColumns("extra", "id * 2\x00 + 1"))

	alterColumns := func(path, rename string) error {
		_, err := evolve.AlterColumns(ctx, []contracts.ColumnAlteration{{Path: path, Rename: &rename}})
		return err
	}
	requireNUL("alter_columns path", alterColumns("text\x00shadow", "renamed"))
	requireNUL("alter_columns rename", alterColumns("text", "renamed\x00tail"))

	dropColumns := func(names ...string) error {
		_, err := evolve.DropColumns(ctx, names)
		return err
	}
	requireNUL("drop_columns name", dropColumns("text\x00shadow"))
	requireNUL("drop_columns later name", dropColumns("f64", "text\x00shadow"))

	afterVersion, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version after failed schema changes: %v", err)
	}
	if afterVersion != beforeVersion {
		t.Fatalf("failed schema changes advanced version from %d to %d", beforeVersion, afterVersion)
	}
	afterSchema, err := table.Schema(ctx)
	if err != nil {
		t.Fatalf("schema after failed schema changes: %v", err)
	}
	if !afterSchema.Equal(beforeSchema) {
		t.Fatalf("failed schema changes altered the schema:\nbefore: %v\nafter:  %v", beforeSchema, afterSchema)
	}
}

// TestIndexManagementRejectsEmbeddedNUL covers index columns, names and FTS
// options. A truncated name would otherwise replace, drop or inspect a
// different index.
func TestIndexManagementRejectsEmbeddedNUL(t *testing.T) {
	table, cleanup := newLegacyUpdateTable(t)
	defer cleanup()
	ctx := context.Background()
	indexes := asIndexManagement(t, table)
	if err := table.CreateIndexWithName(ctx, []string{"id"}, contracts.IndexTypeBTree, "id_idx"); err != nil {
		t.Fatalf("create index: %v", err)
	}
	if err := indexes.WaitForIndex(ctx, []string{"id_idx"}, 30*time.Second); err != nil {
		t.Fatalf("wait for index: %v", err)
	}
	before, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	requireNUL := nulRejection(t)

	requireNUL("create_index column", table.CreateIndex(ctx, []string{"text\x00shadow"}, contracts.IndexTypeBTree))
	requireNUL("create_index name", table.CreateIndexWithName(ctx, []string{"f64"}, contracts.IndexTypeBTree, "id_idx\x00shadow"))
	requireNUL("create_index options name", indexes.CreateIndexWithParams(ctx, []string{"f64"}, contracts.IndexTypeBTree,
		contracts.IndexParams{}, &contracts.CreateIndexOptions{Name: "id_idx\x00shadow", Replace: true}))
	requireNUL("create_index FTS tokenizer", indexes.CreateIndexWithParams(ctx, []string{"text"}, contracts.IndexTypeFts,
		contracts.IndexParams{FtsBaseTokenizer: "simple\x00shadow"}, nil))
	requireNUL("create_index FTS language", indexes.CreateIndexWithParams(ctx, []string{"text"}, contracts.IndexTypeFts,
		contracts.IndexParams{FtsLanguage: "English\x00shadow"}, nil))
	_, err = indexes.IndexStats(ctx, "id_idx\x00shadow")
	requireNUL("index_stats name", err)
	requireNUL("wait_for_index name", indexes.WaitForIndex(ctx, []string{"id_idx\x00shadow"}, time.Second))
	prewarm, ok := table.(contracts.ITablePrewarmIndex)
	if !ok {
		t.Fatal("table does not expose ITablePrewarmIndex")
	}
	requireNUL("prewarm_index name", prewarm.PrewarmIndex(ctx, "id_idx\x00shadow"))
	requireNUL("drop_index name", indexes.DropIndex(ctx, "id_idx\x00shadow"))

	after, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version after failed index calls: %v", err)
	}
	if after != before {
		t.Fatalf("failed index calls advanced version from %d to %d", before, after)
	}
	listed, err := table.GetAllIndexes(ctx)
	if err != nil {
		t.Fatalf("list indexes: %v", err)
	}
	if len(listed) != 1 || listed[0].Name != "id_idx" {
		t.Fatalf("indexes after failed index calls = %+v, want only id_idx", listed)
	}
}

// TestTagsRejectEmbeddedNUL covers tag names. A truncated name would otherwise
// create, move, delete or check out a different tag.
func TestTagsRejectEmbeddedNUL(t *testing.T) {
	table, cleanup := newLegacyUpdateTable(t)
	defer cleanup()
	ctx := context.Background()
	travel, ok := table.(contracts.ITableTimeTravel)
	if !ok {
		t.Fatal("table does not expose ITableTimeTravel")
	}
	versions, err := travel.ListVersions(ctx)
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if len(versions) < 2 {
		t.Fatalf("got %d versions, want at least 2", len(versions))
	}
	tagged := versions[0].Version
	latest := versions[len(versions)-1].Version
	if err := travel.TagCreate(ctx, "keep", tagged); err != nil {
		t.Fatalf("create tag: %v", err)
	}
	before, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version: %v", err)
	}
	requireNUL := nulRejection(t)

	requireNUL("tag_create name", travel.TagCreate(ctx, "new\x00shadow", latest))
	requireNUL("tag_update name", travel.TagUpdate(ctx, "keep\x00shadow", latest))
	_, err = travel.TagGetVersion(ctx, "keep\x00shadow")
	requireNUL("tag_get_version name", err)
	requireNUL("checkout_tag name", travel.CheckoutTag(ctx, "keep\x00shadow"))
	requireNUL("tag_delete name", travel.TagDelete(ctx, "keep\x00shadow"))

	after, err := table.Version(ctx)
	if err != nil {
		t.Fatalf("version after failed tag calls: %v", err)
	}
	if after != before {
		t.Fatalf("failed tag calls moved the table from version %d to %d", before, after)
	}
	tags, err := travel.TagList(ctx)
	if err != nil {
		t.Fatalf("list tags: %v", err)
	}
	if len(tags) != 1 || tags["keep"].Version != tagged {
		t.Fatalf("tags after failed tag calls = %+v, want only keep at version %d", tags, tagged)
	}
}
