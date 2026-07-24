package golang

import (
	"context"
	"testing"

	"github.com/unisghimire/contextos/internal/domain"
	"github.com/unisghimire/contextos/internal/domain/entity"
)

const sampleSrc = `// Package sample demonstrates parsing.
package sample

import (
	"fmt"
	"strings"
)

// Greeter greets people.
type Greeter interface {
	// Greet returns a greeting.
	Greet(name string) string
}

// Server serves greetings.
type Server struct {
	Prefix string
	count  int
}

// MaxCount is the maximum count.
const MaxCount = 100

var defaultPrefix = "Hello"

// NewServer creates a Server.
func NewServer() *Server {
	return &Server{Prefix: defaultPrefix}
}

// Greet implements Greeter.
func (s *Server) Greet(name string) string {
	s.count++
	return fmt.Sprintf("%s, %s", s.Prefix, strings.TrimSpace(name))
}
`

func parseSample(t *testing.T) *domain.ParseResult {
	t.Helper()
	res, err := New().Parse(context.Background(), domain.ParseRequest{
		RepositoryID: "repo1",
		FilePath:     "sample/sample.go",
		Source:       []byte(sampleSrc),
	})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if res == nil {
		t.Fatal("nil result")
	}
	return res
}

func symbolByQualified(res *domain.ParseResult, qualified string) *entity.Symbol {
	for i := range res.Symbols {
		if res.Symbols[i].Qualified == qualified {
			return &res.Symbols[i]
		}
	}
	return nil
}

func TestParse_Symbols(t *testing.T) {
	res := parseSample(t)

	cases := []struct {
		qualified string
		kind      entity.SymbolKind
		exported  bool
	}{
		{"sample.Greeter", entity.KindInterface, true},
		{"sample.Greeter.Greet", entity.KindMethod, true},
		{"sample.Server", entity.KindStruct, true},
		{"sample.Server.Prefix", entity.KindField, true},
		{"sample.Server.count", entity.KindField, false},
		{"sample.MaxCount", entity.KindConstant, true},
		{"sample.defaultPrefix", entity.KindVariable, false},
		{"sample.NewServer", entity.KindFunction, true},
		{"sample.Server.Greet", entity.KindMethod, true},
	}
	for _, c := range cases {
		sym := symbolByQualified(res, c.qualified)
		if sym == nil {
			t.Errorf("missing symbol %q", c.qualified)
			continue
		}
		if sym.Kind != c.kind {
			t.Errorf("%s: kind = %q, want %q", c.qualified, sym.Kind, c.kind)
		}
		if sym.Exported != c.exported {
			t.Errorf("%s: exported = %v, want %v", c.qualified, sym.Exported, c.exported)
		}
		if sym.ID == "" {
			t.Errorf("%s: empty ID", c.qualified)
		}
		if sym.Language != entity.LangGo {
			t.Errorf("%s: language = %q, want go", c.qualified, sym.Language)
		}
	}
}

func TestParse_ParentLinking(t *testing.T) {
	res := parseSample(t)

	server := symbolByQualified(res, "sample.Server")
	greet := symbolByQualified(res, "sample.Server.Greet")
	prefix := symbolByQualified(res, "sample.Server.Prefix")
	if server == nil || greet == nil || prefix == nil {
		t.Fatal("missing symbols for parent-linking test")
	}
	if greet.ParentID != server.ID {
		t.Errorf("method parent = %q, want server ID %q", greet.ParentID, server.ID)
	}
	if prefix.ParentID != server.ID {
		t.Errorf("field parent = %q, want server ID %q", prefix.ParentID, server.ID)
	}
	if greet.Container != "sample.Server" {
		t.Errorf("method container = %q, want sample.Server", greet.Container)
	}
}

func TestParse_Signatures(t *testing.T) {
	res := parseSample(t)

	want := map[string]string{
		"sample.NewServer":     "func NewServer() *Server",
		"sample.Server.Greet":  "func (s *Server) Greet(name string) string",
		"sample.Greeter.Greet": "Greet(name string) string",
		"sample.Server":        "type Server struct",
		"sample.Greeter":       "type Greeter interface",
	}
	for q, sig := range want {
		sym := symbolByQualified(res, q)
		if sym == nil {
			t.Errorf("missing symbol %q", q)
			continue
		}
		if sym.Signature != sig {
			t.Errorf("%s: signature = %q, want %q", q, sym.Signature, sig)
		}
	}
}

func TestParse_Docs(t *testing.T) {
	res := parseSample(t)
	server := symbolByQualified(res, "sample.Server")
	if server == nil {
		t.Fatal("missing Server")
	}
	if server.Doc != "Server serves greetings." {
		t.Errorf("Server doc = %q", server.Doc)
	}
}

func TestParse_Imports(t *testing.T) {
	res := parseSample(t)

	imports := map[string]bool{}
	for _, ref := range res.References {
		if ref.Kind == entity.RefImport {
			imports[ref.ToName] = true
		}
	}
	for _, want := range []string{"fmt", "strings"} {
		if !imports[want] {
			t.Errorf("missing import reference %q", want)
		}
	}
}

func TestParse_Calls(t *testing.T) {
	res := parseSample(t)
	greet := symbolByQualified(res, "sample.Server.Greet")
	if greet == nil {
		t.Fatal("missing Greet")
	}

	calls := map[string]string{} // toName -> fromSymbolID
	for _, ref := range res.References {
		if ref.Kind == entity.RefCall {
			calls[ref.ToName] = ref.FromSymbolID
		}
	}
	for _, want := range []string{"fmt.Sprintf", "strings.TrimSpace"} {
		from, ok := calls[want]
		if !ok {
			t.Errorf("missing call reference %q", want)
			continue
		}
		if from != greet.ID {
			t.Errorf("call %q from = %q, want Greet ID %q", want, from, greet.ID)
		}
	}
}

func TestParse_RangesWithinSource(t *testing.T) {
	res := parseSample(t)
	n := uint32(len(sampleSrc))
	for _, sym := range res.Symbols {
		if sym.Range.End.Byte > n || sym.Range.Start.Byte > sym.Range.End.Byte {
			t.Errorf("%s: invalid range %s (source is %d bytes)", sym.Qualified, sym.Range, n)
		}
		if sym.NameRange.Start.Byte < sym.Range.Start.Byte {
			t.Errorf("%s: name range starts before decl range", sym.Qualified)
		}
	}
}

func TestParse_PartialOnSyntaxError(t *testing.T) {
	// A file with a trailing syntax error should still yield the symbols that
	// precede it, together with a non-nil error.
	src := `package broken

func Good() int { return 1 }

func Bad( {
`
	res, err := New().Parse(context.Background(), domain.ParseRequest{
		RepositoryID: "r",
		FilePath:     "broken.go",
		Source:       []byte(src),
	})
	if err == nil {
		t.Fatal("expected a syntax error")
	}
	if symbolByQualified(res, "broken.Good") == nil {
		t.Error("expected best-effort recovery of the valid Good function")
	}
}

func TestLanguage(t *testing.T) {
	if got := New().Language(); got != entity.LangGo {
		t.Errorf("Language() = %q, want go", got)
	}
}
