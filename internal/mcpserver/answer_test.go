package mcpserver

import (
	"context"
	"reflect"
	"testing"

	"github.com/amasok/asagao/internal/wire"
)

// An answer with a note, or with the fields of an approval, has them by embedding the
// parts addTool looks for (Issue #385): a Note written by hand would never be cleaned of
// control characters, nor tell what the record could not write.
func TestAnswersEmbedTheirParts(t *testing.T) {
	s := &Server{app: wire.AgentUseCases(seedNumeric(t)), ContextDir: t.TempDir()}
	s.New(context.Background())
	noted, awaiting := reflect.TypeFor[notedAnswer](), reflect.TypeFor[awaitingAnswer]()
	for i, n := range s.registered {
		ty := s.outTypes[i]
		if ty.Kind() != reflect.Struct {
			t.Errorf("%s: its answer is a %s, not a struct", n, ty)
			continue
		}
		p := reflect.PointerTo(ty)
		if _, ok := ty.FieldByName("Note"); ok != p.Implements(noted) {
			t.Errorf("%s: %s has Note %v, is a notedAnswer %v: embed answerNote", n, ty, ok, !ok)
		}
		if _, ok := ty.FieldByName("AwaitingApproval"); ok != p.Implements(awaiting) {
			t.Errorf("%s: %s has AwaitingApproval %v, is an awaitingAnswer %v: embed answerSent, answerNote and answerApproval", n, ty, ok, !ok)
		}
	}
}
