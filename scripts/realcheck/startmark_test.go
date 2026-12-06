package main

import (
	"testing"

	"github.com/amasok/asagao/internal/domain/plan"
	"github.com/amasok/asagao/internal/readmodel"
)

// startOnDropped is a copy of the reason asagao records (the program itself imports only
// the standard library): a changed message must change the copy too (#178).
func TestStartOnDroppedIsTheRecordedReason(t *testing.T) {
	if want := readmodel.PlanUnavailableMessage(plan.StartOn); startOnDropped != want {
		t.Fatalf("startOnDropped = %q, want %q", startOnDropped, want)
	}
}
