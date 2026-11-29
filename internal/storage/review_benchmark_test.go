package storage

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
)

func BenchmarkFileGet(b *testing.B) {
	for _, size := range []int{1, 100, 1000, 10000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			store, err := NewFile(filepath.Join(b.TempDir(), "urls.json"), zerolog.Nop())
			if err != nil {
				b.Fatal(err)
			}
			rows := make([]URL, size)
			for i := range rows {
				rows[i] = URL{ID: fmt.Sprint(i), OriginalURL: fmt.Sprintf("https://example.test/%d", i), UserID: "owner"}
			}
			ctx := context.Background()
			if _, err := store.SaveBatch(ctx, rows); err != nil {
				b.Fatal(err)
			}
			key := rows[size-1].ID
			b.ReportAllocs()
			for b.Loop() {
				if _, ok, err := store.Get(ctx, key); err != nil || !ok {
					b.Fatal("get failed")
				}
			}
		})
	}
}
func BenchmarkMemoryParallelGet(b *testing.B) {
	store := NewMemory()
	ctx := context.Background()
	if err := store.Save(ctx, "id", "https://example.test"); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, ok, err := store.Get(ctx, "id"); err != nil || !ok {
				b.Error("get failed")
				return
			}
		}
	})
}
