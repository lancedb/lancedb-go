// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: Copyright The LanceDB Authors

package tests

import (
	"context"
	"os"
	"sort"
	"testing"

	"github.com/apache/arrow/go/v17/arrow"
	"github.com/apache/arrow/go/v17/arrow/array"
	"github.com/apache/arrow/go/v17/arrow/memory"
	"github.com/stretchr/testify/require"

	"github.com/lancedb/lancedb-go/pkg/contracts"
	"github.com/lancedb/lancedb-go/pkg/internal"
	"github.com/lancedb/lancedb-go/pkg/lancedb"
)

// TestCreateIndex_LabelList builds a LabelList index on a list<string>
// column, checks that it is listed with the right type, and checks that
// array filters on that column return the same rows before and after the
// index exists.
func TestCreateIndex_LabelList(t *testing.T) {
	ctx := context.Background()
	tempDir, err := os.MkdirTemp("", "lancedb_test_label_list_")
	require.NoError(t, err)
	defer os.RemoveAll(tempDir)

	conn, err := lancedb.Connect(ctx, tempDir, nil)
	require.NoError(t, err)
	defer conn.Close()

	arrowSchema := arrow.NewSchema([]arrow.Field{
		{Name: "id", Type: arrow.PrimitiveTypes.Int32, Nullable: false},
		{Name: "tags", Type: arrow.ListOf(arrow.BinaryTypes.String), Nullable: true},
	}, nil)
	schema, err := internal.NewSchema(arrowSchema)
	require.NoError(t, err)

	table, err := conn.CreateTable(ctx, "label_list", schema)
	require.NoError(t, err)
	defer table.Close()

	rows := []struct {
		id   int32
		tags []string // nil is a null list
	}{
		{1, []string{"go", "db"}},
		{2, []string{"rust"}},
		{3, []string{"go", "ml"}},
		{4, []string{}},
		{5, nil},
		{6, []string{"db", "ml"}},
	}

	pool := memory.NewGoAllocator()
	builder := array.NewRecordBuilder(pool, arrowSchema)
	defer builder.Release()
	idBuilder := builder.Field(0).(*array.Int32Builder)
	tagsBuilder := builder.Field(1).(*array.ListBuilder)
	tagBuilder := tagsBuilder.ValueBuilder().(*array.StringBuilder)
	for _, row := range rows {
		idBuilder.Append(row.id)
		if row.tags == nil {
			tagsBuilder.AppendNull()
			continue
		}
		tagsBuilder.Append(true)
		tagBuilder.AppendValues(row.tags, nil)
	}
	record := builder.NewRecord()
	defer record.Release()
	require.NoError(t, table.Add(ctx, record, nil))

	filters := []struct {
		where string
		want  []int
	}{
		{"array_has_any(tags, ['go'])", []int{1, 3}},
		{"array_has_any(tags, ['rust', 'ml'])", []int{2, 3, 6}},
		{"array_has_all(tags, ['db', 'ml'])", []int{6}},
		{"array_contains(tags, 'db')", []int{1, 6}},
		{"array_has_any(tags, ['missing'])", []int{}},
	}
	selectIDs := func(where string) []int {
		t.Helper()
		result, err := table.Select(ctx, contracts.QueryConfig{Columns: []string{"id"}, Where: where})
		require.NoError(t, err, where)
		ids := make([]int, 0, len(result))
		for _, row := range result {
			id, ok := row["id"].(float64)
			require.True(t, ok, "id should be float64, got %T", row["id"])
			ids = append(ids, int(id))
		}
		sort.Ints(ids)
		return ids
	}

	for _, f := range filters {
		require.Equal(t, f.want, selectIDs(f.where), "before index: %s", f.where)
	}

	require.NoError(t, table.CreateIndexWithName(ctx, []string{"tags"}, contracts.IndexTypeLabelList, "tags_label_list_idx"))

	indexes, err := table.GetAllIndexes(ctx)
	require.NoError(t, err)
	require.Len(t, indexes, 1)
	require.Equal(t, "tags_label_list_idx", indexes[0].Name)
	require.Equal(t, []string{"tags"}, indexes[0].Columns)
	require.Equal(t, "LabelList", indexes[0].IndexType)

	stats, err := asIndexManagement(t, table).IndexStats(ctx, "tags_label_list_idx")
	require.NoError(t, err)
	require.NotNil(t, stats)
	require.Equal(t, "LabelList", stats.IndexType)
	require.Equal(t, int64(len(rows)), stats.NumIndexedRows)
	require.Equal(t, int64(0), stats.NumUnindexedRows)

	for _, f := range filters {
		require.Equal(t, f.want, selectIDs(f.where), "after index: %s", f.where)
	}
}
