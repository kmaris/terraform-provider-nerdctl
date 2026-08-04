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
	_ datasource.DataSource              = (*volumesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*volumesDataSource)(nil)
)

// NewVolumesDataSource returns the nerdctl_volumes data source.
func NewVolumesDataSource() datasource.DataSource { return &volumesDataSource{} }

type volumesDataSource struct {
	client *nerdctl.Client
}

type volumesDataSourceModel struct {
	Filters types.Set  `tfsdk:"filter"`
	Volumes types.List `tfsdk:"volumes"`
}

// volumesItemModel is one element of the `volumes` list; its fields mirror the
// computed attributes of the singular nerdctl_volume data source.
type volumesItemModel struct {
	Name       types.String `tfsdk:"name"`
	Mountpoint types.String `tfsdk:"mountpoint"`
	Labels     types.Map    `tfsdk:"labels"`
}

var volumesItemType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":       types.StringType,
	"mountpoint": types.StringType,
	"labels":     types.MapType{ElemType: types.StringType},
}}

func (d *volumesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volumes"
}

func (d *volumesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists named volumes, optionally narrowed by one or more filters. " +
			"Common filter keys are `label` and `name`.",
		Attributes: map[string]schema.Attribute{
			"volumes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching volumes.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Volume name.",
						},
						"mountpoint": schema.StringAttribute{
							Computed:    true,
							Description: "Directory on the host backing the volume.",
						},
						"labels": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "User labels on the volume.",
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

func (d *volumesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSourceProviderData(req, resp)
}

func (d *volumesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg volumesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := []string{"volume", "ls", "-q"}
	fargs, diags := filterArgs(ctx, cfg.Filters)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	args = append(args, fargs...)

	out, err := d.client.Run(ctx, args...)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list volumes", err.Error())
		return
	}
	names := splitLines(out)

	items := []volumesItemModel{}
	if len(names) > 0 {
		infos, err := inspectVolumes(ctx, d.client, names)
		if err != nil {
			resp.Diagnostics.AddError("Failed to inspect volumes", err.Error())
			return
		}
		for _, info := range infos {
			labels, ldiags := types.MapValueFrom(ctx, types.StringType, stripNerdctlLabels(info.Labels))
			resp.Diagnostics.Append(ldiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, volumesItemModel{
				Name:       types.StringValue(info.Name),
				Mountpoint: types.StringValue(info.Mountpoint),
				Labels:     labels,
			})
		}
	}

	list, diags := types.ListValueFrom(ctx, volumesItemType, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Volumes = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
