package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kmaris/terraform-provider-nerdctl/internal/nerdctl"
)

var (
	_ datasource.DataSource              = (*networksDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*networksDataSource)(nil)
)

// NewNetworksDataSource returns the nerdctl_networks data source.
func NewNetworksDataSource() datasource.DataSource { return &networksDataSource{} }

type networksDataSource struct {
	client *nerdctl.Client
}

type networksDataSourceModel struct {
	Filters  types.Set  `tfsdk:"filter"`
	Networks types.List `tfsdk:"networks"`
}

// networksItemModel is one element of the `networks` list; its fields mirror
// the computed attributes of the singular nerdctl_network data source.
type networksItemModel struct {
	Name    types.String `tfsdk:"name"`
	ID      types.String `tfsdk:"id"`
	Subnet  types.String `tfsdk:"subnet"`
	Gateway types.String `tfsdk:"gateway"`
	Labels  types.Map    `tfsdk:"labels"`
}

var networksItemType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":    types.StringType,
	"id":      types.StringType,
	"subnet":  types.StringType,
	"gateway": types.StringType,
	"labels":  types.MapType{ElemType: types.StringType},
}}

func (d *networksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_networks"
}

func (d *networksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists CNI networks, optionally narrowed by one or more filters. " +
			"Common filter keys are `label` and `name`. The driver is not reported by `network inspect`.",
		Attributes: map[string]schema.Attribute{
			"networks": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching networks.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Network name.",
						},
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "Network ID as reported by `nerdctl network inspect`.",
						},
						"subnet": schema.StringAttribute{
							Computed:    true,
							Description: "Subnet in CIDR notation.",
						},
						"gateway": schema.StringAttribute{
							Computed:    true,
							Description: "Gateway address within `subnet`.",
						},
						"labels": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "User labels on the network (nerdctl bookkeeping labels are filtered out).",
						},
					},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"filter": filterBlock(),
		},
	}
}

func (d *networksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSourceProviderData(req, resp)
}

func (d *networksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg networksDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := []string{"network", "ls", "-q"}
	fargs, diags := filterArgs(ctx, cfg.Filters)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	args = append(args, fargs...)

	out, err := d.client.Run(ctx, args...)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list networks", err.Error())
		return
	}
	names := splitLines(out)

	items := []networksItemModel{}
	if len(names) > 0 {
		infos, err := inspectNetworks(ctx, d.client, names)
		if err != nil {
			resp.Diagnostics.AddError("Failed to inspect networks", err.Error())
			return
		}
		for _, info := range infos {
			labels, ldiags := types.MapValueFrom(ctx, types.StringType, stripNerdctlLabels(info.Labels))
			resp.Diagnostics.Append(ldiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			item := networksItemModel{
				Name:    types.StringValue(info.Name),
				ID:      types.StringValue(info.ID),
				Subnet:  types.StringNull(),
				Gateway: types.StringNull(),
				Labels:  labels,
			}
			if len(info.IPAM.Config) > 0 {
				item.Subnet = types.StringValue(info.IPAM.Config[0].Subnet)
				item.Gateway = types.StringValue(info.IPAM.Config[0].Gateway)
			}
			items = append(items, item)
		}
	}

	list, diags := types.ListValueFrom(ctx, networksItemType, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Networks = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
