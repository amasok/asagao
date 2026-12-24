package tui

import (
	"fmt"
	"testing"

	"github.com/amasok/asagao/internal/domain/approval"
	"github.com/amasok/asagao/internal/readmodel"
)

// Security review of #290 (L4): moving down a long list keeps at most maxPreviews previews
// while the overlay is open, forgetting those farthest from the cursor (and first those no
// longer listed); the cursor's is kept.
func TestApprovalPreviewsBounded(t *testing.T) {
	h, _ := splitHarness(t, 100, 40)
	var items []readmodel.ApprovalItem
	for i := range 20 {
		items = append(items, readmodel.ApprovalItem{ID: fmt.Sprintf("apv%02d", i), State: approval.StateAwaiting, Sealed: true, Fingerprint: "fp"})
	}
	h.m.apv.items, h.m.apv.cursor = items, 10
	h.m.apv.previews = map[string]*approvalView{"gone": {id: "gone", loadedAt: testNow}}
	for i, it := range items {
		if i != 10 {
			h.m.apv.previews[it.ID] = &approvalView{id: it.ID, loadedAt: testNow, listFP: "fp", listState: approval.StateAwaiting}
		}
	}
	h.m.apv.previewLoading = ""
	if !h.m.previewShown() {
		t.Fatalf("the preview is not shown")
	}
	if cmd := h.m.loadPreview(); cmd == nil {
		t.Fatalf("the cursor's preview is not read")
	}
	if n := len(h.m.apv.previews); n != maxPreviews {
		t.Errorf("%d previews kept, want %d", n, maxPreviews)
	}
	if p := h.m.apv.previews["apv10"]; p == nil || p.phase != apvLoading {
		t.Errorf("the cursor's preview was forgotten: %+v", p)
	}
	for _, id := range []string{"gone", "apv00", "apv01", "apv19"} {
		if h.m.apv.previews[id] != nil {
			t.Errorf("%s kept (far from the cursor)", id)
		}
	}
	for _, id := range []string{"apv09", "apv11", "apv05", "apv15"} {
		if h.m.apv.previews[id] == nil {
			t.Errorf("%s forgotten (near the cursor)", id)
		}
	}
}
