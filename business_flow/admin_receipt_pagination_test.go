package businessflow

import (
	"math"
	"testing"
)

func TestAdminReceiptPagination(t *testing.T) {
	p := adminReceiptPagination(101, 50, 49)
	if p.Page != 0 || *p.Offset != 49 || p.NextOffset == nil || *p.NextOffset != 99 || p.TotalPages != 3 {
		t.Fatalf("unaligned pagination: %+v", p)
	}
	p = adminReceiptPagination(2, math.MaxInt, 0)
	if p.Page != 1 || p.TotalPages != 1 || p.NextOffset != nil {
		t.Fatalf("maximum limit: %+v", p)
	}
	p = adminReceiptPagination(101, 50, 100)
	if p.Page != 3 || p.NextOffset != nil {
		t.Fatalf("last page: %+v", p)
	}
}
