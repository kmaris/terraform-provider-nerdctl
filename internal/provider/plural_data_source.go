package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// filterBlockModel is one `filter { name = "..." values = [...] }` block,
// shared by every plural (list) data source. Each value becomes a separate
// `--filter <name>=<value>` argument, which nerdctl ANDs together.
type filterBlockModel struct {
	Name   types.String `tfsdk:"name"`
	Values types.List   `tfsdk:"values"`
}

// filterBlock returns the schema for the repeatable `filter` block used by the
// plural data sources. Filter keys are passed straight through to nerdctl,
// which validates them (and rejects unknown ones) at apply time.
func filterBlock() schema.SetNestedBlock {
	return schema.SetNestedBlock{
		Description: "Filter results. Repeatable; an object must match every block. " +
			"Passed through to nerdctl as `--filter <name>=<value>`. Supported keys and " +
			"value syntax depend on the object kind and your nerdctl version; unknown keys " +
			"cause an error when the data source is read.",
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:    true,
					Description: "Filter key, e.g. `label` or `name`.",
				},
				"values": schema.ListAttribute{
					ElementType: types.StringType,
					Required:    true,
					Description: "Values for this key. Each is applied as a separate `--filter` argument (ANDed together).",
				},
			},
		},
	}
}

// filterArgs expands the `filter` blocks into `--filter name=value` arguments
// suitable for appending to a nerdctl `ls`/`ps` invocation.
func filterArgs(ctx context.Context, filters types.Set) ([]string, diag.Diagnostics) {
	var diags diag.Diagnostics
	if filters.IsNull() || filters.IsUnknown() {
		return nil, diags
	}
	var blocks []filterBlockModel
	diags.Append(filters.ElementsAs(ctx, &blocks, false)...)
	if diags.HasError() {
		return nil, diags
	}
	var args []string
	for _, b := range blocks {
		var vals []string
		diags.Append(b.Values.ElementsAs(ctx, &vals, false)...)
		if diags.HasError() {
			return nil, diags
		}
		for _, v := range vals {
			args = append(args, "--filter", b.Name.ValueString()+"="+v)
		}
	}
	return args, diags
}

// splitLines returns the non-empty, trimmed lines of command output, used to
// read the identifiers printed by `nerdctl <kind> ls -q`.
func splitLines(out string) []string {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if s := strings.TrimSpace(l); s != "" {
			lines = append(lines, s)
		}
	}
	return lines
}
