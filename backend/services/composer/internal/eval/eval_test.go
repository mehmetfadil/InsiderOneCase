package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/mehmetfadil/InsiderOneCase/backend/services/composer/internal/llm"
)

// TestMock runs the eval set against the mock LLM. It tests the path around the
// model, not the quality of Claude's answers.
func TestMock(t *testing.T) {
	var out strings.Builder
	if failed := Run(context.Background(), llm.Mock{}, &out); failed > 0 {
		t.Error(out.String())
	}
}
