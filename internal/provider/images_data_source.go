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
	_ datasource.DataSource              = (*imagesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*imagesDataSource)(nil)
)

// NewImagesDataSource returns the nerdctl_images data source.
func NewImagesDataSource() datasource.DataSource { return &imagesDataSource{} }

type imagesDataSource struct {
	client *nerdctl.Client
}

type imagesDataSourceModel struct {
	Filters types.Set  `tfsdk:"filter"`
	Images  types.List `tfsdk:"images"`
}

// imagesItemModel is one element of the `images` list. Because `image ls -q`
// yields unique image IDs, each element is one image and `repo_tags` carries
// its (possibly several) references.
type imagesItemModel struct {
	ID         types.String `tfsdk:"id"`
	RepoTags   types.List   `tfsdk:"repo_tags"`
	RepoDigest types.String `tfsdk:"repo_digest"`
}

var imagesItemType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":          types.StringType,
	"repo_tags":   types.ListType{ElemType: types.StringType},
	"repo_digest": types.StringType,
}}

func (d *imagesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_images"
}

func (d *imagesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists images present on the host, optionally narrowed by one or more filters. " +
			"Common filter keys are `reference`, `label`, and `dangling`. Each element is a unique " +
			"image; `repo_tags` holds its references.",
		Attributes: map[string]schema.Attribute{
			"images": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Matching images.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Computed:    true,
							Description: "Image ID (digest) as reported by `nerdctl image inspect`.",
						},
						"repo_tags": schema.ListAttribute{
							ElementType: types.StringType,
							Computed:    true,
							Description: "Repository references (e.g. `alpine:3`) pointing at this image. Empty for untagged images.",
						},
						"repo_digest": schema.StringAttribute{
							Computed:    true,
							Description: "Immutable digest reference, e.g. `alpine@sha256:...`, usable as a container `image`; null when the image has no repo digest.",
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

func (d *imagesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFromDataSourceProviderData(req, resp)
}

func (d *imagesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg imagesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := []string{"image", "ls", "-q"}
	fargs, diags := filterArgs(ctx, cfg.Filters)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	args = append(args, fargs...)

	out, err := d.client.Run(ctx, args...)
	if err != nil {
		resp.Diagnostics.AddError("Failed to list images", err.Error())
		return
	}
	ids := splitLines(out)

	items := []imagesItemModel{}
	if len(ids) > 0 {
		infos, err := inspectImages(ctx, d.client, ids)
		if err != nil {
			resp.Diagnostics.AddError("Failed to inspect images", err.Error())
			return
		}
		for _, info := range infos {
			tags, tdiags := types.ListValueFrom(ctx, types.StringType, info.RepoTags)
			resp.Diagnostics.Append(tdiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			item := imagesItemModel{
				ID:         types.StringValue(info.ID),
				RepoTags:   tags,
				RepoDigest: types.StringNull(),
			}
			if info.RepoDigest != "" {
				item.RepoDigest = types.StringValue(info.RepoDigest)
			}
			items = append(items, item)
		}
	}

	list, diags := types.ListValueFrom(ctx, imagesItemType, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	cfg.Images = list

	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
