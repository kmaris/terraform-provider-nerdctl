package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/kmaris/terraform-provider-nerdctl/internal/nerdctl"
)

var (
	_ datasource.DataSource              = (*containersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*containersDataSource)(nil)
)

// NewContainersDataSource returns the nerdctl_containers data source.
func NewContainersDataSource() datasource.DataSource { return &containersDataSource{} }

type containersDataSource struct {
	client *nerdctl.Client
}

type containersDataSourceModel struct {
	Filters    types.Set  `tfsdk:"filter"`
	Containers types.List `tfsdk:"containers"`
}

// containersItemModel is one element of the `containers` list; its fields
// mirror the computed attributes of the singular nerdctl_container data
// source.
type containersItemModel struct {
	Name       types.String  `tfsdk:"name"`
	ID         types.String  `tfsdk:"id"`
	Image      types.String  `tfsdk:"image"`
	Status     types.String  `tfsdk:"status"`
	Running    types.Bool    `tfsdk:"running"`
	Pid        types.Int64   `tfsdk:"pid"`
	Restart    types.String  `tfsdk:"restart"`
	Memory     types.Int64   `tfsdk:"memory"`
	Cpus       types.Float64 `tfsdk:"cpus"`
	Privileged types.Bool    `tfsdk:"privileged"`
	Networks   types.List    `tfsdk:"networks"`
	Labels     types.Map     `tfsdk:"labels"`
	Env        types.Map     `tfsdk:"env"`
	Ports      types.List    `tfsdk:"ports"`
}

var containersItemType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"name":       types.StringType,
	"id":         types.StringType,
	"image":      types.StringType,
	"status":     types.StringType,
	"running":    types.BoolType,
	"pid":        types.Int64Type,
	"restart":    types.StringType,
	"memory":     types.Int64Type,
	"cpus":       types.Float64Type,
	"privileged": types.BoolType,
	"networks":   types.ListType{ElemType: types.StringType},
	"labels":     types.MapType{ElemType: types.StringType},
	"env":        types.MapType{ElemType: types.StringType},
	"ports":      types.ListType{ElemType: portObjectType},
}}

func (d *containersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_containers"
}

func (d *containersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists containers (including stopped ones), optionally narrowed by one or more filters. " +
			"Common filter keys are `label`, `name`, `status`, and `ancestor`.",
		Attributes: map[string]schema.Attribute{
			"containers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching containers.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Computed:    true,
							Description: "Container name.",
						},
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "Container ID.",
						},
						"image": schema.StringAttribute{
							Computed:    true,
							Description: "Image the container runs, with the implied `docker.io` registry prefixes stripped.",
						},
						"status": schema.StringAttribute{
							Computed:    true,
							Description: "Container state: `created`, `running`, `paused`, `restarting`, `removing`, `exited`, or `dead`.",
						},
						"running": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the container is currently running.",
						},
						"pid": schema.Int64Attribute{
							Computed:    true,
							Description: "Host PID of the container's main process, or `0` when not running.",
						},
						"restart": schema.StringAttribute{
							Computed:    true,
							Description: "Restart policy: `no`, `always`, `unless-stopped`, or `on-failure[:max-retries]`.",
						},
						"memory": schema.Int64Attribute{
							Computed:    true,
							Description: "Memory limit in bytes, or `0` when unlimited.",
						},
						"cpus": schema.Float64Attribute{
							Computed:    true,
							Description: "CPU limit in cores derived from the cgroup quota and period, or `0` when unlimited.",
						},
						"privileged": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the container runs with extended privileges.",
						},
						"networks": schema.ListAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "Networks the container is attached to, in interface order.",
						},
						"labels": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "Labels on the container (nerdctl and containerd bookkeeping labels are filtered out).",
						},
						"env": schema.MapAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "Every environment variable in the container's spec, including image and runtime defaults.",
						},
						"ports": schema.ListNestedAttribute{
							Computed:    true,
							Description: "Published ports.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"internal": schema.Int64Attribute{
										Computed:    true,
										Description: "Port inside the container.",
									},
									"external": schema.Int64Attribute{
										Computed:    true,
										Description: "Port published on the host.",
									},
									"protocol": schema.StringAttribute{
										Computed:    true,
										Description: "`tcp`, `udp`, or `sctp`.",
									},
								},
							},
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

func (d *containersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSourceProviderData(req, resp)
}

func (d *containersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg containersDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// -a so stopped containers are listed too, matching the docker provider.
	args := []string{"ps", "-a", "-q"}
	fargs, diags := filterArgs(ctx, cfg.Filters)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	args = append(args, fargs...)

	out, err := d.client.Run(ctx, args...)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list containers", err.Error())
		return
	}
	ids := splitLines(out)

	items := []containersItemModel{}
	if len(ids) > 0 {
		out, err := d.client.Run(ctx, append([]string{"container", "inspect"}, ids...)...)
		if err != nil {
			resp.Diagnostics.AddError("Failed to inspect containers", err.Error())
			return
		}
		infos, err := parseContainerInspects(out)
		if err != nil {
			resp.Diagnostics.AddError("Failed to parse container inspect output", err.Error())
			return
		}
		for i := range infos {
			info := &infos[i]
			item, idiags := d.containerItem(ctx, info)
			resp.Diagnostics.Append(idiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			items = append(items, item)
		}
	}

	list, diags := types.ListValueFrom(ctx, containersItemType, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Containers = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}

func (d *containersDataSource) containerItem(ctx context.Context, info *containerInspect) (containersItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	item := containersItemModel{
		Name:       types.StringValue(info.name()),
		ID:         types.StringValue(info.ID),
		Image:      types.StringValue(normalizeImageRef(info.Image)),
		Status:     types.StringValue(info.State.Status),
		Running:    types.BoolValue(info.State.Running),
		Pid:        types.Int64Value(int64(info.State.Pid)),
		Restart:    types.StringValue(info.restartPolicy()),
		Memory:     types.Int64Value(info.HostConfig.Memory),
		Cpus:       types.Float64Value(info.cpus()),
		Privileged: types.BoolValue(info.HostConfig.Privileged),
	}

	networks, d1 := types.ListValueFrom(ctx, types.StringType, info.networks())
	diags.Append(d1...)
	item.Networks = networks

	labels, d2 := types.MapValueFrom(ctx, types.StringType, info.userLabels(nil))
	diags.Append(d2...)
	item.Labels = labels

	env, d3 := types.MapValueFrom(ctx, types.StringType, info.envMap())
	diags.Append(d3...)
	item.Env = env

	ports, err := info.portModels()
	if err != nil {
		diags.AddError("Failed to parse container ports", err.Error())
		return item, diags
	}
	portList, d4 := types.ListValueFrom(ctx, portObjectType, ports)
	diags.Append(d4...)
	item.Ports = portList

	return item, diags
}
