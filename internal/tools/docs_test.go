package tools

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gslbme/gslbme-mcp/internal/config"
)

var update = flag.Bool("update", false, "write docs/tools.md")

const toolsPage = "../../docs/tools.md"

// docs/tools.md is generated from the tools, with "make docs".
func TestDocs(t *testing.T) {
	r, err := start(t, config.Full).session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("# Tools\n\nThis page is generated from the code by `make docs`. Do not edit it.\n\n" +
		"What a tool needs: **read** tools are always there, **write** tools with `GSLBME_ACCESS=write` (the default) or `full`,\n" +
		"and **full** tools only with `GSLBME_ACCESS=full`.\n")
	for _, group := range []string{"read", "write", "full"} {
		fmt.Fprintf(&b, "\n## Access level: %s\n", group)
		for _, tool := range r.Tools {
			if access(tool) == group {
				describe(t, &b, tool)
			}
		}
	}
	if *update {
		if err := os.WriteFile(toolsPage, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	have, err := os.ReadFile(toolsPage)
	if err != nil {
		t.Fatal(err)
	}
	if string(have) != b.String() {
		t.Error("docs/tools.md is out of date, run: make docs")
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range r.Tools {
		if !strings.Contains(string(readme), "`"+tool.Name+"`") {
			t.Errorf("README.md does not mention %s", tool.Name)
		}
	}
}

func access(tool *mcp.Tool) string {
	switch {
	case tool.Annotations.ReadOnlyHint:
		return "read"
	case tool.Name == "delete_zone" || tool.Name == "delete_geohost":
		return "full"
	}
	return "write"
}

func describe(t *testing.T, b *strings.Builder, tool *mcp.Tool) {
	t.Helper()
	fmt.Fprintf(b, "\n### %s\n\n%s\n", tool.Name, tool.Description)
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Properties) == 0 {
		b.WriteString("\nNo arguments.\n")
		return
	}
	b.WriteString("\n| Argument | Type | Meaning |\n|---|---|---|\n")
	rows(b, &s, "")
}

func rows(b *strings.Builder, s *jsonschema.Schema, prefix string) {
	names := s.PropertyOrder
	if len(names) == 0 {
		for name := range s.Properties {
			names = append(names, name)
		}
		// Required arguments first.
		slices.SortFunc(names, func(x, y string) int {
			if a, b := slices.Contains(s.Required, x), slices.Contains(s.Required, y); a != b {
				if a {
					return -1
				}
				return 1
			}
			return strings.Compare(x, y)
		})
	}
	for _, name := range names {
		p := s.Properties[name]
		kind, meaning := p.Type, p.Description
		if p.Items != nil {
			kind = "list of " + p.Items.Type + "s"
		}
		if slices.Contains(s.Required, name) {
			kind += ", required"
		}
		if len(p.Enum) > 0 {
			var values []string
			for _, v := range p.Enum {
				values = append(values, fmt.Sprintf("`%v`", v))
			}
			meaning = strings.TrimPrefix(meaning+". One of ", ". ") + strings.Join(values, ", ")
		}
		fmt.Fprintf(b, "| `%s%s` | %s | %s |\n", prefix, name, kind, strings.ReplaceAll(meaning, "|", `\|`))
		if p.Items != nil && len(p.Items.Properties) > 0 {
			rows(b, p.Items, prefix+name+"[].")
		}
		rows(b, p, prefix+name+".")
	}
}
